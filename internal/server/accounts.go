package server

import (
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"notes/internal/auth"
	"notes/internal/store"
)

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9._@-]{1,63}$`)

func cleanName(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func (s *Server) cookieName() string {
	if s.cfg.Secure() {
		return "__Host-notes"
	}
	return "notes"
}

func (s *Server) setCookie(w http.ResponseWriter, token string, age time.Duration) {
	c := &http.Cookie{Name: s.cookieName(), Value: token, Path: "/", HttpOnly: true, Secure: s.cfg.Secure(),
		SameSite: http.SameSiteStrictMode, MaxAge: int(age / time.Second)}
	if token == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

func (s *Server) session(r *http.Request) (*session, error) {
	c, err := r.Cookie(s.cookieName())
	if err != nil {
		return nil, errAuth
	}
	u, ses, err := s.st.SessionUser(r.Context(), auth.HashToken(c.Value), s.clientIP(r))
	if errors.Is(err, store.ErrNotFound) {
		return nil, errAuth
	}
	if err != nil {
		return nil, err
	}
	return &session{u, ses}, nil
}

func (s *Server) begin(w http.ResponseWriter, r *http.Request, u *store.User) error {
	token := auth.NewToken()
	agent := r.UserAgent()
	if len(agent) > 300 {
		agent = agent[:300]
	}
	err := s.st.CreateSession(r.Context(), auth.HashToken(token), &store.Session{ID: auth.NewID(), UserID: u.ID, IP: s.clientIP(r),
		Agent: strings.ToValidUTF8(agent, "")})
	if err != nil {
		return err
	}
	s.setCookie(w, token, store.SessionMax)
	return reply(w, http.StatusOK, map[string]any{"user": u})
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) error {
	has, err := s.st.HasUsers(r.Context())
	if err != nil {
		return err
	}
	out := map[string]any{"setup": !has, "maxUpload": s.cfg.MaxUpload, "maxImport": s.cfg.MaxImport}
	switch ses, err := s.session(r); {
	case err == nil:
		out["user"], out["quota"] = ses.user, s.cfg.Quota
	case !errors.Is(err, errAuth):
		return err
	}
	return reply(w, http.StatusOK, out)
}

// newUser checks the name and password and hashes the password.
func newUser(r *http.Request, username, password string) (*store.User, error) {
	username = cleanName(username)
	if !validName.MatchString(username) {
		return nil, fail(http.StatusBadRequest, "username_invalid")
	}
	if err := auth.CheckPassword(password, username); err != nil {
		return nil, fail(http.StatusBadRequest, err.Error())
	}
	hash, err := auth.Hash(r.Context(), password)
	return &store.User{ID: auth.NewID(), Username: username, PassHash: hash}, err
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Code, Username, Password string }
	if err := decode(w, r, small, &in); err != nil {
		return err
	}
	if ok, wait := s.loginIP.Allow(auth.IPKey(s.clientIP(r))); !ok {
		return tooMany(wait)
	}
	if s.setupCode == "" {
		return errForbidden
	}
	got, want := auth.HashToken(auth.NormalizeRecovery(in.Code)), auth.HashToken(auth.NormalizeRecovery(s.setupCode))
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return fail(http.StatusForbidden, "setup_code")
	}
	u, err := newUser(r, in.Username, in.Password)
	if err != nil {
		return err
	}
	if err := s.st.CreateFirstUser(r.Context(), u); errors.Is(err, store.ErrExists) {
		return errForbidden
	} else if err != nil {
		return err
	}
	slog.Info("first account created", "ip", s.clientIP(r))
	return s.begin(w, r, u)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Username, Password, Code string }
	if err := decode(w, r, small, &in); err != nil {
		return err
	}
	name, ip := cleanName(in.Username), auth.IPKey(s.clientIP(r))
	if !validName.MatchString(name) {
		name = "" // nobody's name; keeps the keys of the limiters short
	}
	pair := name + "\x00" + ip
	for _, l := range []struct {
		l   *auth.Limiter
		key string
	}{{s.loginIP, ip}, {s.loginPair, pair}, {s.loginUser, name}} {
		if ok, wait := l.l.Allow(l.key); !ok {
			slog.Warn("login throttled", "ip", s.clientIP(r))
			return tooMany(wait)
		}
	}
	bad := fail(http.StatusUnauthorized, "login")
	u, err := s.st.UserByName(r.Context(), name)
	if errors.Is(err, store.ErrNotFound) {
		if _, err := auth.Verify(r.Context(), in.Password, s.dummyHash); err != nil {
			return err
		}
		slog.Warn("login failed", "ip", s.clientIP(r), "reason", "unknown user")
		return bad
	}
	if err != nil {
		return err
	}
	match, err := auth.Verify(r.Context(), in.Password, u.PassHash)
	if err != nil {
		return err
	}
	if !match || u.Disabled {
		slog.Warn("login failed", "ip", s.clientIP(r), "user", u.Username)
		return bad
	}
	if u.TOTP {
		if in.Code == "" {
			return fail(http.StatusUnauthorized, "code_required")
		}
		if ok, wait := s.codes.Allow(u.ID); !ok {
			return tooMany(wait)
		}
		if !s.secondFactor(r, u, in.Code) {
			slog.Warn("login failed", "ip", s.clientIP(r), "user", u.Username, "reason", "code")
			return fail(http.StatusUnauthorized, "code_wrong")
		}
		s.codes.Reset(u.ID)
	}
	s.loginPair.Reset(pair)
	slog.Info("login", "ip", s.clientIP(r), "user", u.Username)
	return s.begin(w, r, u)
}

func (s *Server) secondFactor(r *http.Request, u *store.User, code string) bool {
	if step, ok := auth.CheckTOTP(u.TOTPSecret, code, u.TOTPLast, time.Now()); ok {
		return s.st.UseTOTPStep(r.Context(), u.ID, step) == nil
	}
	return s.st.UseRecoveryCode(r.Context(), u.ID, auth.HashToken(auth.NormalizeRecovery(code))) == nil
}

// reauth asks for the password again before a sensitive change.
func (s *Server) reauth(r *http.Request, ses *session, password string) error {
	if ok, wait := s.confirm.Allow(ses.user.ID); !ok {
		return tooMany(wait)
	}
	match, err := auth.Verify(r.Context(), password, ses.user.PassHash)
	if err != nil {
		return err
	}
	if !match {
		return fail(http.StatusForbidden, "password_wrong")
	}
	s.confirm.Reset(ses.user.ID)
	return nil
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, ses *session) error {
	if err := s.st.DeleteSession(r.Context(), ses.user.ID, ses.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	s.setCookie(w, "", 0)
	w.Header().Set("Clear-Site-Data", `"cache"`)
	return ok(w)
}

func (s *Server) sessions(w http.ResponseWriter, r *http.Request, ses *session) error {
	list, err := s.st.Sessions(r.Context(), ses.user.ID)
	if err != nil {
		return err
	}
	for _, x := range list {
		x.Current = x.ID == ses.ID
	}
	return reply(w, http.StatusOK, list)
}

func (s *Server) endSession(w http.ResponseWriter, r *http.Request, ses *session) error {
	if err := s.st.DeleteSession(r.Context(), ses.user.ID, r.PathValue("id")); err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request, ses *session) error {
	var in struct{ Password, New string }
	if err := decode(w, r, small, &in); err != nil {
		return err
	}
	if err := s.reauth(r, ses, in.Password); err != nil {
		return err
	}
	if err := auth.CheckPassword(in.New, ses.user.Username); err != nil {
		return fail(http.StatusBadRequest, err.Error())
	}
	hash, err := auth.Hash(r.Context(), in.New)
	if err != nil {
		return err
	}
	if err := s.st.SetPassword(r.Context(), ses.user.ID, hash, ses.ID); err != nil {
		return err
	}
	slog.Info("password changed", "user", ses.user.Username)
	return ok(w)
}

func (s *Server) totpStart(w http.ResponseWriter, r *http.Request, ses *session) error {
	if err := s.passwordOnly(w, r, ses); err != nil {
		return err
	}
	secret := auth.NewTOTPSecret()
	if err := s.st.SetTOTPSecret(r.Context(), ses.user.ID, secret); err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]string{"secret": auth.TOTPSecretText(secret),
		"url": auth.TOTPURL(secret, ses.user.Username, s.cfg.PublicURL.Hostname())})
}

func (s *Server) totpEnable(w http.ResponseWriter, r *http.Request, ses *session) error {
	var in struct{ Code string }
	if err := decode(w, r, small, &in); err != nil {
		return err
	}
	if ok, wait := s.codes.Allow(ses.user.ID); !ok {
		return tooMany(wait)
	}
	if ses.user.TOTP || ses.user.TOTPSecret == nil {
		return errBad
	}
	step, match := auth.CheckTOTP(ses.user.TOTPSecret, in.Code, 0, time.Now())
	if !match {
		return fail(http.StatusForbidden, "code_wrong")
	}
	codes := auth.NewRecoveryCodes()
	hashes := make([][]byte, len(codes))
	for i, c := range codes {
		hashes[i] = auth.HashToken(auth.NormalizeRecovery(c))
	}
	if err := s.st.EnableTOTP(r.Context(), ses.user.ID, step, hashes); err != nil {
		return err
	}
	s.codes.Reset(ses.user.ID)
	slog.Info("second factor enabled", "user", ses.user.Username)
	return reply(w, http.StatusOK, map[string]any{"codes": codes})
}

func (s *Server) totpDisable(w http.ResponseWriter, r *http.Request, ses *session) error {
	if err := s.passwordOnly(w, r, ses); err != nil {
		return err
	}
	if err := s.st.DisableTOTP(r.Context(), ses.user.ID); err != nil {
		return err
	}
	slog.Info("second factor disabled", "user", ses.user.Username)
	return ok(w)
}

func (s *Server) passwordOnly(w http.ResponseWriter, r *http.Request, ses *session) error {
	var in struct{ Password string }
	if err := decode(w, r, small, &in); err != nil {
		return err
	}
	return s.reauth(r, ses, in.Password)
}

func (s *Server) link(r *http.Request, token string) (*store.Link, error) {
	if ok, wait := s.loginIP.Allow(auth.IPKey(s.clientIP(r))); !ok {
		return nil, tooMany(wait)
	}
	l, err := s.st.LinkByToken(r.Context(), auth.HashToken(token))
	if errors.Is(err, store.ErrNotFound) {
		return nil, fail(http.StatusNotFound, "link_invalid")
	}
	return l, err
}

func (s *Server) linkInfo(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Token string }
	if err := decode(w, r, small, &in); err != nil {
		return err
	}
	l, err := s.link(r, in.Token)
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]any{"reset": l.UserID != "", "username": l.Username})
}

func (s *Server) linkAccept(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Token, Username, Password string }
	if err := decode(w, r, small, &in); err != nil {
		return err
	}
	l, err := s.link(r, in.Token)
	if err != nil {
		return err
	}
	if l.UserID != "" {
		u, err := newUser(r, l.Username, in.Password)
		if err != nil {
			return err
		}
		if err := s.st.AcceptReset(r.Context(), l.ID, l.UserID, u.PassHash); err != nil {
			return err
		}
		slog.Info("password reset", "user", l.Username, "ip", s.clientIP(r))
		if u, err = s.st.UserByID(r.Context(), l.UserID); err != nil {
			return err
		}
		if u.Disabled {
			return fail(http.StatusUnauthorized, "login")
		}
		return s.begin(w, r, u)
	}
	u, err := newUser(r, in.Username, in.Password)
	if err != nil {
		return err
	}
	if err := s.st.AcceptInvite(r.Context(), l.ID, u); errors.Is(err, store.ErrExists) {
		return fail(http.StatusConflict, "username_taken")
	} else if err != nil {
		return err
	}
	slog.Info("invitation accepted", "user", u.Username, "ip", s.clientIP(r))
	return s.begin(w, r, u)
}
