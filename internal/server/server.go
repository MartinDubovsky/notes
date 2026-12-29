// Package server is the HTTP interface: a JSON API, attachments and the embedded client.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"notes/internal/auth"
	"notes/internal/backup"
	"notes/internal/config"
	"notes/internal/media"
	"notes/internal/store"
)

type Server struct {
	cfg     *config.Config
	st      *store.Store
	files   *media.Files
	backup  *backup.Manager
	handler http.Handler

	setupCode string
	dummyHash string

	loginIP   *auth.Limiter // every attempt from one address
	loginPair *auth.Limiter // one account from one address
	loginUser *auth.Limiter // one account from anywhere
	codes     *auth.Limiter // second factor of one account
	confirm   *auth.Limiter // repeated password of a signed-in user

	uploads   sync.Map      // attachment ids being written
	importing chan struct{} // one import at a time
	parsing   chan struct{} // notes being parsed, which can take many times their size
	busy      slots
}

// slots bounds how many costly requests of one account run at once.
type slots struct {
	mu   sync.Mutex
	used map[string]int
}

// perUser leaves room for a few devices: each of them sends one request after another.
const perUser = 6

func (s *slots) take(ctx context.Context, userID string) (release func(), err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for {
		s.mu.Lock()
		if s.used[userID] < perUser {
			s.used[userID]++
			s.mu.Unlock()
			return func() {
				s.mu.Lock()
				defer s.mu.Unlock()
				if s.used[userID]--; s.used[userID] == 0 {
					delete(s.used, userID)
				}
			}, nil
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, tooMany(10 * time.Second)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func New(ctx context.Context, cfg *config.Config, st *store.Store, files *media.Files, bk *backup.Manager, web fs.FS) (*Server, error) {
	s := &Server{
		cfg: cfg, st: st, files: files, backup: bk,
		loginIP:   auth.NewLimiter(30, 20*time.Second),
		loginPair: auth.NewLimiter(8, time.Minute),
		loginUser: auth.NewLimiter(100, 20*time.Second),
		codes:     auth.NewLimiter(10, 5*time.Minute),
		confirm:   auth.NewLimiter(10, time.Minute),
		importing: make(chan struct{}, 1),
		parsing:   make(chan struct{}, 2),
		busy:      slots{used: map[string]int{}},
	}
	var err error
	// An unknown user name costs the same time as a wrong password.
	if s.dummyHash, err = auth.Hash(ctx, auth.NewToken()); err != nil {
		return nil, err
	}
	has, err := st.HasUsers(ctx)
	if err != nil {
		return nil, err
	}
	if !has {
		s.setupCode = auth.NewRecoveryCodes()[0]
	}
	static, err := newStatic(web, s.indexCSP())
	if err != nil {
		return nil, err
	}
	s.handler, err = s.routes(static)
	return s, err
}

// SetupCode is needed to make the first account. It is empty once there is one.
func (s *Server) SetupCode() string { return s.setupCode }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }

// HTTPServer has short time limits. The few slow handlers extend their own.
func (s *Server) HTTPServer() *http.Server {
	return &http.Server{
		Addr: s.cfg.Addr, Handler: s,
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 2 * time.Minute,
		MaxHeaderBytes: 32 << 10,
		ErrorLog:       slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn),
	}
}

type session struct {
	user *store.User
	*store.Session
}

type authed func(http.ResponseWriter, *http.Request, *session) error

func (s *Server) routes(static http.Handler) (http.Handler, error) {
	mux := http.NewServeMux()
	public := func(pattern string, h func(http.ResponseWriter, *http.Request) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) { s.finish(w, r, h(w, r)) })
	}
	user := func(pattern string, h authed) {
		public(pattern, func(w http.ResponseWriter, r *http.Request) error {
			ses, err := s.session(r)
			if err != nil {
				return err
			}
			return h(w, r, ses)
		})
	}
	// costly is for requests that take memory or disk space while they run.
	costly := func(pattern string, h authed) {
		user(pattern, func(w http.ResponseWriter, r *http.Request, ses *session) error {
			release, err := s.busy.take(r.Context(), ses.user.ID)
			if err != nil {
				return err
			}
			defer release()
			return h(w, r, ses)
		})
	}
	admin := func(pattern string, h authed) {
		user(pattern, func(w http.ResponseWriter, r *http.Request, ses *session) error {
			if !ses.user.Admin {
				return errForbidden
			}
			return h(w, r, ses)
		})
	}

	public("GET /api/status", s.status)
	public("POST /api/setup", s.setup)
	public("POST /api/login", s.login)
	public("POST /api/link", s.linkInfo)
	public("POST /api/link/accept", s.linkAccept)

	user("POST /api/logout", s.logout)
	user("GET /api/sessions", s.sessions)
	user("DELETE /api/sessions/{id}", s.endSession)
	user("POST /api/password", s.changePassword)
	user("POST /api/totp/start", s.totpStart)
	user("POST /api/totp/enable", s.totpEnable)
	user("POST /api/totp/disable", s.totpDisable)

	costly("GET /api/sync", s.sync)
	costly("PUT /api/notes/{id}", s.putNote)
	user("DELETE /api/notes/{id}", s.deleteNote)
	user("PUT /api/labels/{id}", s.putLabel)
	user("DELETE /api/labels/{id}", s.deleteLabel)
	costly("POST /api/notes/{id}/files/{fid}", s.upload)
	user("GET /api/files/{fid}", s.getFile)
	user("DELETE /api/files/{fid}", s.deleteFile)
	costly("GET /api/export", s.export)
	costly("POST /api/import", s.importZip)

	admin("GET /api/admin/users", s.users)
	admin("POST /api/admin/invites", s.invite)
	admin("DELETE /api/admin/links/{id}", s.deleteLink)
	admin("POST /api/admin/users/{id}/reset", s.resetUser)
	admin("POST /api/admin/users/{id}/disabled", s.disableUser)
	admin("POST /api/admin/users/{id}/delete", s.deleteUser)
	admin("GET /api/admin/backup", s.backupStatus)
	admin("POST /api/admin/backup/run", s.backupRun)
	admin("POST /api/admin/backup/key", s.backupKey)

	public("/api/", func(http.ResponseWriter, *http.Request) error { return errNotFound })
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.st.Ping(r.Context()); err != nil {
			http.Error(w, "database", http.StatusServiceUnavailable)
		}
	})
	mux.Handle("/", static)

	guard := http.NewCrossOriginProtection()
	if err := guard.AddTrustedOrigin(s.cfg.PublicURL.String()); err != nil {
		return nil, err
	}
	guard.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slog.Warn("cross-origin request refused", "ip", s.clientIP(r), "path", r.URL.Path)
		s.finish(w, r, errForbidden)
	}))
	return s.headers(s.ownHost(guard.Handler(mux))), nil
}

// ownHost refuses other domain names. Without this a foreign website could point its own name at this
// server and talk to it from a visitor's browser (DNS rebinding). Such a name always has a dot and is not an address.
func (s *Server) ownHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := (&url.URL{Host: r.Host}).Hostname()
		if !strings.EqualFold(host, s.cfg.PublicURL.Hostname()) && strings.Contains(host, ".") && net.ParseIP(host) == nil {
			slog.Warn("request for another host name refused, see NOTES_PUBLIC_URL", "ip", s.clientIP(r), "host", host)
			http.Error(w, "This host name does not match NOTES_PUBLIC_URL.", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) indexCSP() string {
	return strings.Join([]string{
		"default-src 'none'", "script-src 'self'", "style-src 'self'", "font-src 'self'", "connect-src 'self'",
		"img-src 'self' blob: data:", "media-src 'self' blob:", "manifest-src 'self'", "worker-src 'self'",
		"base-uri 'none'", "form-action 'none'", "frame-ancestors 'none'",
		"require-trusted-types-for 'script'", "trusted-types svelte-trusted-html notes-worker",
	}, "; ")
}

func (s *Server) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; sandbox")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "microphone=(self), camera=(), geolocation=(), payment=(), usb=(), display-capture=()")
		h.Set("Cache-Control", "no-store")
		if s.cfg.Secure() {
			h.Set("Strict-Transport-Security", "max-age=63072000")
		}
		next.ServeHTTP(w, r)
	})
}

// clientIP believes only the X-Forwarded-For entries that our own proxies added.
func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.ProxyHops > 0 {
		parts := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		if i := len(parts) - s.cfg.ProxyHops; i >= 0 {
			if ip := net.ParseIP(strings.TrimSpace(parts[i])); ip != nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type apiError struct {
	status int
	code   string
	wait   time.Duration
	body   map[string]any
}

func (e *apiError) Error() string { return e.code }

func fail(status int, code string) *apiError { return &apiError{status: status, code: code} }

var (
	errAuth      = fail(http.StatusUnauthorized, "auth")
	errForbidden = fail(http.StatusForbidden, "forbidden")
	errNotFound  = fail(http.StatusNotFound, "not_found")
	errBad       = fail(http.StatusBadRequest, "bad_request")
	errTooLarge  = fail(http.StatusRequestEntityTooLarge, "too_large")
)

func tooMany(wait time.Duration) *apiError {
	return &apiError{status: http.StatusTooManyRequests, code: "slow_down", wait: wait}
}

// finish turns an error into a JSON answer. Details of unexpected errors go to the log only.
func (s *Server) finish(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		return
	}
	var e *apiError
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &e):
	case errors.Is(err, store.ErrNotFound):
		e = errNotFound
	case errors.Is(err, store.ErrInvalid):
		e = errBad
	case errors.As(err, &tooBig), errors.Is(err, media.ErrTooLarge):
		e = errTooLarge
	case errors.Is(err, store.ErrQuota):
		e = fail(http.StatusInsufficientStorage, "quota")
	case r.Context().Err() != nil, errors.Is(err, io.ErrUnexpectedEOF):
		e = fail(http.StatusBadRequest, "interrupted")
	default:
		slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
		e = fail(http.StatusInternalServerError, "internal")
	}
	body := map[string]any{"error": e.code}
	if e.wait > 0 {
		secs := int(e.wait/time.Second) + 1
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		body["wait"] = secs
	}
	for k, v := range e.body {
		body[k] = v
	}
	reply(w, e.status, body)
}

func reply(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v) // an error here means the client left
	return nil
}

func ok(w http.ResponseWriter) error { return reply(w, http.StatusOK, struct{}{}) }

func decode(w http.ResponseWriter, r *http.Request, limit int64, v any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	if err := d.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return errTooLarge
		}
		return errBad
	}
	if _, err := d.Token(); err != io.EOF {
		return errBad
	}
	return nil
}

const small = 8 << 10

func extend(w http.ResponseWriter, d time.Duration) {
	c := http.NewResponseController(w)
	c.SetReadDeadline(time.Now().Add(d))
	c.SetWriteDeadline(time.Now().Add(d))
}
