package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"crypto/hmac"
	"crypto/sha1"
	"encoding/binary"

	"notes/internal/auth"
	"notes/internal/backup"
	"notes/internal/config"
	"notes/internal/media"
	"notes/internal/store"
)

const password = "zelený traktor na lúke"

type app struct {
	t   *testing.T
	s   *Server
	dir string
}

type client struct {
	*app
	cookie string
	ip     string
}

func newApp(t *testing.T) *app {
	d := t.TempDir()
	pub, _ := url.Parse("https://notes.test")
	cfg := &config.Config{DataDir: d, BackupDir: filepath.Join(d, "backup"), PublicURL: pub, ProxyHops: 1, MaxUpload: 1 << 20, MaxImport: 4 << 20, Quota: 3 << 20}
	st, err := store.Open(t.Context(), cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	files, err := media.NewFiles(cfg.FilesDir(), cfg.TmpDir())
	if err != nil {
		t.Fatal(err)
	}
	bk, err := backup.New(cfg.BackupDir, cfg.TmpDir(), d, cfg.IdentityPath(), "", st, files)
	if err != nil {
		t.Fatal(err)
	}
	web := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}, "assets/a-1.js": {Data: []byte("x")}, ".gitkeep": {}}
	s, err := New(t.Context(), cfg, st, files, bk, web)
	if err != nil {
		t.Fatal(err)
	}
	return &app{t, s, d}
}

type result struct {
	*httptest.ResponseRecorder
	json map[string]any
}

func (c *client) do(method, path string, body any, header ...string) result {
	c.t.Helper()
	var r io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		r = strings.NewReader(b)
	case []byte:
		r = bytes.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		r = bytes.NewReader(j)
	}
	req := httptest.NewRequest(method, path, r)
	req.Host = "notes.test"
	req.Header.Set("X-Forwarded-For", "6.6.6.6, "+c.ip)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if c.cookie != "" {
		req.Header.Set("Cookie", c.cookie)
	}
	for i := 0; i < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	c.s.ServeHTTP(w, req)
	res := result{w, nil}
	json.Unmarshal(w.Body.Bytes(), &res.json)
	for _, k := range w.Result().Cookies() {
		if k.MaxAge > 0 {
			c.cookie = k.Name + "=" + k.Value
		}
	}
	return res
}

func (c *client) want(status int, method, path string, body any, header ...string) result {
	c.t.Helper()
	r := c.do(method, path, body, header...)
	if r.Code != status {
		c.t.Fatalf("%s %s: status %d, want %d: %.300s", method, path, r.Code, status, r.Body)
	}
	return r
}

func (a *app) client(ip string) *client { return &client{app: a, ip: ip} }

func (a *app) admin() *client {
	c := a.client("10.0.0.1")
	c.want(200, "POST", "/api/setup", map[string]string{"code": a.s.SetupCode(), "username": "Admin", "password": password})
	return c
}

func (a *app) member(admin *client, name string) *client {
	link := admin.want(200, "POST", "/api/admin/invites", nil).json["url"].(string)
	_, token, _ := strings.Cut(link, "/#/invite/")
	c := a.client("10.0.0.2")
	c.want(200, "POST", "/api/link/accept", map[string]string{"token": token, "username": name, "password": password})
	return c
}

func (c *client) note(title string) string {
	c.t.Helper()
	id := auth.NewID()
	c.want(200, "PUT", "/api/notes/"+id, map[string]any{"base": 0, "note": noteBody(title)})
	return id
}

func noteBody(title string) map[string]any {
	return map[string]any{"title": title, "kind": "text", "color": "default", "position": 1.5, "createdAt": 1, "updatedAt": 1}
}

func TestSetup(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.client("10.0.0.1")
	if r := c.want(200, "GET", "/api/status", nil); r.json["setup"] != true {
		t.Error("setup not announced")
	}
	in := map[string]string{"code": "wrong", "username": "admin", "password": password}
	c.want(403, "POST", "/api/setup", in)
	in["code"], in["password"] = strings.ToUpper(a.s.SetupCode()), "short"
	c.want(400, "POST", "/api/setup", in)
	in["password"] = password
	r := c.want(200, "POST", "/api/setup", in)
	k := r.Header().Get("Set-Cookie")
	for _, want := range []string{"__Host-notes=", "HttpOnly", "Secure", "SameSite=Strict", "Path=/"} {
		if !strings.Contains(k, want) {
			t.Errorf("cookie %q lacks %s", k, want)
		}
	}
	if strings.Contains(r.Body.String(), "argon2") {
		t.Error("the answer holds the password hash")
	}
	a.client("10.0.0.9").want(403, "POST", "/api/setup", in)
}

func TestLogin(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.admin()
	c := a.client("10.0.0.3")
	c.want(401, "GET", "/api/sync?since=0", nil)
	x := c.want(401, "POST", "/api/login", map[string]string{"username": "nobody", "password": password})
	y := c.want(401, "POST", "/api/login", map[string]string{"username": "admin", "password": "wrong wrong wrong"})
	if x.Body.String() != y.Body.String() {
		t.Error("the answer tells whether a user exists")
	}
	c.want(200, "POST", "/api/login", map[string]string{"username": " ADMIN ", "password": password})
	c.want(200, "GET", "/api/sync?since=0", nil)
	old := *c
	c.want(200, "POST", "/api/logout", nil)
	old.want(401, "GET", "/api/sync?since=0", nil)
}

func TestLoginThrottle(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.admin()
	c := a.client("10.0.0.3")
	last := result{}
	for range 9 {
		last = c.do("POST", "/api/login", map[string]string{"username": "admin", "password": "wrong wrong wrong"})
	}
	if last.Code != 429 || last.Header().Get("Retry-After") == "" {
		t.Fatalf("ninth attempt: %d", last.Code)
	}
	// Neither a forged header nor the attack may matter to the owner at another address.
	c.want(429, "POST", "/api/login", map[string]string{"username": "admin", "password": password}, "X-Forwarded-For", "1.2.3.4, 10.0.0.3")
	a.client("10.0.0.4").want(200, "POST", "/api/login", map[string]string{"username": "admin", "password": password})
}

func TestCrossOrigin(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.admin()
	c.want(403, "POST", "/api/admin/invites", nil, "Sec-Fetch-Site", "cross-site")
	c.want(403, "POST", "/api/admin/invites", nil, "Sec-Fetch-Site", "same-site")
	c.want(403, "POST", "/api/admin/invites", nil, "Sec-Fetch-Site", "", "Origin", "https://evil.test")
}

func totp(secret string, at time.Time) string {
	key, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(at.Unix()/30))
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	sum := m.Sum(nil)
	o := sum[19] & 15
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(sum[o:])&0x7fffffff%1000000)
}

func TestSecondFactor(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.admin()
	c.want(403, "POST", "/api/totp/start", map[string]string{"password": "nope nope nope"})
	secret := c.want(200, "POST", "/api/totp/start", map[string]string{"password": password}).json["secret"].(string)
	d := a.client("10.0.0.5")
	in := map[string]string{"username": "admin", "password": password}
	d.want(200, "POST", "/api/login", in) // not in force before it is confirmed
	code := totp(secret, time.Now())
	codes := c.want(200, "POST", "/api/totp/enable", map[string]string{"code": code}).json["codes"].([]any)

	d.cookie = ""
	if r := d.want(401, "POST", "/api/login", in); r.json["error"] != "code_required" {
		t.Error(r.json)
	}
	in["code"] = code
	d.want(401, "POST", "/api/login", in) // used while enabling
	in["code"] = totp(secret, time.Now().Add(30*time.Second))
	d.want(200, "POST", "/api/login", in)
	in["code"] = strings.ToUpper(codes[0].(string))
	d.want(200, "POST", "/api/login", in)
	d.want(401, "POST", "/api/login", in)
	c.want(403, "POST", "/api/totp/disable", map[string]string{"password": "x"})
	c.want(200, "POST", "/api/totp/disable", map[string]string{"password": password})
}

func TestAccountsAdministration(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.admin()
	m := a.member(admin, "eva")
	for _, p := range []string{"/api/admin/users", "/api/admin/backup"} {
		m.want(403, "GET", p, nil)
	}
	m.want(403, "POST", "/api/admin/invites", nil)
	m.want(403, "POST", "/api/admin/backup/key", map[string]string{"password": password})

	var id string
	for _, u := range admin.want(200, "GET", "/api/admin/users", nil).json["users"].([]any) {
		u := u.(map[string]any)
		if u["username"] == "eva" {
			id = u["id"].(string)
		} else {
			admin.want(403, "POST", "/api/admin/users/"+u["id"].(string)+"/disabled", map[string]bool{"disabled": true})
		}
	}
	link := admin.want(200, "POST", "/api/admin/users/"+id+"/reset", map[string]string{"password": password}).json["url"].(string)
	_, token, _ := strings.Cut(link, "/#/reset/")
	n := a.client("10.0.0.7")
	if r := n.want(200, "POST", "/api/link", map[string]string{"token": token}); r.json["username"] != "eva" || r.json["reset"] != true {
		t.Error(r.json)
	}
	n.want(200, "POST", "/api/link/accept", map[string]string{"token": token, "password": "iné dlhé heslo tu"})
	m.want(401, "GET", "/api/sessions", nil)
	n.want(404, "POST", "/api/link/accept", map[string]string{"token": token, "password": "iné dlhé heslo tu"})

	admin.want(200, "POST", "/api/admin/users/"+id+"/disabled", map[string]bool{"disabled": true})
	n.want(401, "GET", "/api/sessions", nil)
	n.want(401, "POST", "/api/login", map[string]string{"username": "eva", "password": "iné dlhé heslo tu"})
	admin.want(403, "POST", "/api/admin/users/"+id+"/delete", map[string]string{"password": "x"})
	admin.want(200, "POST", "/api/admin/users/"+id+"/delete", map[string]string{"password": password})
}

func TestPasswordChangeEndsOtherSessions(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.admin()
	d := a.client("10.0.0.5")
	d.want(200, "POST", "/api/login", map[string]string{"username": "admin", "password": password})
	c.want(400, "POST", "/api/password", map[string]string{"password": password, "new": "short"})
	c.want(200, "POST", "/api/password", map[string]string{"password": password, "new": "celkom iné heslo"})
	c.want(200, "GET", "/api/sessions", nil)
	d.want(401, "GET", "/api/sessions", nil)
}

func TestNotes(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.admin()
	id := c.note("prvá")
	c.want(200, "PUT", "/api/notes/"+id, map[string]any{"base": 1, "note": noteBody("druhá")})
	r := c.want(409, "PUT", "/api/notes/"+id, map[string]any{"base": 1, "note": noteBody("tretia")})
	if r.json["note"].(map[string]any)["title"] != "druhá" {
		t.Error("the conflict lacks the stored note")
	}
	bad := noteBody("x")
	bad["color"] = "url(evil)"
	c.want(400, "PUT", "/api/notes/"+id, map[string]any{"base": 2, "note": bad})
	c.want(404, "PUT", "/api/notes/..%2f..%2fx", map[string]any{"base": 0, "note": noteBody("x")})
	c.want(413, "PUT", "/api/notes/"+id, map[string]any{"base": 2, "note": map[string]any{"body": strings.Repeat("a", 3<<20)}})

	m := a.member(c, "eva")
	if r := m.want(200, "GET", "/api/sync?since=0", nil); len(r.json["notes"].([]any)) != 0 {
		t.Error("eva sees the notes of admin")
	}
	m.want(404, "DELETE", "/api/notes/"+id+"?base=2", nil)
	c.want(409, "DELETE", "/api/notes/"+id+"?base=1", nil)
	c.want(200, "DELETE", "/api/notes/"+id+"?base=2", nil)

	lid := auth.NewID()
	c.want(200, "PUT", "/api/labels/"+lid, map[string]string{"name": "  práca   doma "})
	c.want(400, "PUT", "/api/labels/"+lid, map[string]string{"name": "  "})
	r = c.want(200, "GET", "/api/sync?since=0", nil)
	if l := r.json["labels"].([]any); len(l) != 1 || l[0].(map[string]any)["name"] != "práca doma" {
		t.Error(l)
	}
}

func (a *app) onDisk() (n int) {
	for _, d := range []string{"files", "tmp"} {
		filepath.WalkDir(filepath.Join(a.dir, d), func(p string, e os.DirEntry, err error) error {
			if err == nil && !e.IsDir() {
				n++
			}
			return nil
		})
	}
	return n
}

func TestFiles(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.admin()
	id, fid := c.note("x"), auth.NewID()
	evil := "<html><script>alert(document.cookie)</script></html>"
	up := "/api/notes/" + id + "/files/" + fid + "?name=" + url.QueryEscape(`../"zlé".png`)
	r := c.want(200, "POST", up, evil, "Content-Type", "image/png")
	if f := r.json["files"].([]any)[0].(map[string]any); f["kind"] != "file" || f["name"] != "zlé.png" {
		t.Errorf("%v", f)
	}
	if r := c.want(200, "POST", up, evil); len(r.json["files"].([]any)) != 1 {
		t.Error("a retry made a second attachment")
	}
	r = c.want(200, "GET", "/api/files/"+fid, nil)
	h := r.Header()
	if h.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") ||
		h.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("HTML is served with %v", h)
	}
	if r.Body.String() != evil {
		t.Error("content changed")
	}

	audio := auth.NewID()
	c.want(200, "POST", "/api/notes/"+id+"/files/"+audio+"?name=a.webm", "\x1aE\xdf\xa3webm0123456789", "Content-Type", "audio/webm")
	r = c.want(206, "GET", "/api/files/"+audio, nil, "Range", "bytes=8-9")
	if r.Body.String() != "01" || r.Header().Get("Content-Type") != "audio/webm" {
		t.Errorf("range: %q %v", r.Body, r.Header())
	}

	m := a.member(c, "eva")
	m.want(404, "GET", "/api/files/"+fid, nil)
	m.want(404, "DELETE", "/api/files/"+fid, nil)
	m.want(404, "POST", "/api/notes/"+id+"/files/"+auth.NewID()+"?name=a", "x")

	before := a.onDisk()
	big := strings.Repeat("x", 1<<20+1)
	c.want(413, "POST", "/api/notes/"+id+"/files/"+auth.NewID()+"?name=a", big)
	req := httptest.NewRequest("POST", "/api/notes/"+id+"/files/"+auth.NewID()+"?name=a", io.MultiReader(strings.NewReader(big))) // no length
	req.Host = "notes.test"
	req.Header.Set("Cookie", c.cookie)
	w := httptest.NewRecorder()
	a.s.ServeHTTP(w, req)
	if w.Code != 413 {
		t.Errorf("unknown length: %d", w.Code)
	}
	half := big[:1<<20]
	c.want(200, "POST", "/api/notes/"+id+"/files/"+auth.NewID()+"?name=a", half)
	c.want(200, "POST", "/api/notes/"+id+"/files/"+auth.NewID()+"?name=a", half)
	c.want(507, "POST", "/api/notes/"+id+"/files/"+auth.NewID()+"?name=a", half)
	if n := a.onDisk(); n != before+2 {
		t.Errorf("%d files on disk, want %d", n, before+2)
	}

	c.want(200, "DELETE", "/api/files/"+audio, nil)
	c.want(200, "DELETE", "/api/notes/"+id+"?base=1", nil)
	if n := a.onDisk(); n != 0 {
		t.Errorf("%d files survive their note", n)
	}
}

type broken struct{ n int }

func (b *broken) Read(p []byte) (int, error) {
	if b.n++; b.n > 3 {
		return 0, io.ErrUnexpectedEOF
	}
	return copy(p, "partial"), nil
}

func TestInterruptedUpload(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.admin()
	id := c.note("x")
	req := httptest.NewRequest("POST", "/api/notes/"+id+"/files/"+auth.NewID()+"?name=a", &broken{})
	req.Host = "notes.test"
	req.Header.Set("Cookie", c.cookie)
	w := httptest.NewRecorder()
	a.s.ServeHTTP(w, req)
	if w.Code != 400 || a.onDisk() != 0 {
		t.Errorf("status %d, %d files", w.Code, a.onDisk())
	}
}

func TestImportExport(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.admin()
	c.note("exportovaná")
	r := c.want(200, "GET", "/api/export", nil)
	if _, err := zip.NewReader(bytes.NewReader(r.Body.Bytes()), int64(r.Body.Len())); err != nil {
		t.Fatal(err)
	}
	m := a.member(c, "eva")
	if r := m.want(200, "POST", "/api/import", r.Body.Bytes()); r.json["notes"] != 1.0 {
		t.Error(r.json)
	}
	if r := m.want(400, "POST", "/api/import", "junk"); r.json["error"] != "not_zip" {
		t.Error(r.json)
	}
}

func TestBackupAPI(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.admin()
	c.want(403, "POST", "/api/admin/backup/key", map[string]string{"password": "x"})
	if r := c.want(200, "POST", "/api/admin/backup/key", map[string]string{"password": password}); !strings.HasPrefix(r.json["key"].(string), "AGE-SECRET-KEY-") {
		t.Error("no key")
	}
	c.want(200, "POST", "/api/admin/backup/run", nil)
	for range 100 {
		if r := c.want(200, "GET", "/api/admin/backup", nil); r.json["lastOk"] != 0.0 {
			if r.json["keySaved"] != true || r.json["sameDisk"] != true {
				t.Error(r.json)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("no backup")
}

func TestStaticAndHeaders(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.client("10.0.0.1")
	r := c.want(200, "GET", "/", nil)
	csp := r.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "unsafe") || r.Header().Get("Strict-Transport-Security") == "" {
		t.Errorf("%v", r.Header())
	}
	if r := c.want(200, "GET", "/assets/a-1.js", nil); !strings.Contains(r.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("%v", r.Header())
	}
	for _, p := range []string{"/.gitkeep", "/assets/", "/assets/../../etc/passwd", "/notes.db", "/x"} {
		if r := c.do("GET", p, nil); r.Code == 200 {
			t.Errorf("%s is served", p)
		}
	}
	c.want(404, "GET", "/api/nothing", nil)
	c.want(200, "GET", "/healthz", nil)
}

// Every route except these must refuse a visitor who is not signed in.
func TestAnonymousAccess(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.admin()
	id := auth.NewID()
	routes := map[string][]string{
		"GET":    {"/api/sessions", "/api/sync?since=0", "/api/files/" + id, "/api/export", "/api/admin/users", "/api/admin/backup"},
		"PUT":    {"/api/notes/" + id, "/api/labels/" + id},
		"DELETE": {"/api/sessions/" + id, "/api/notes/" + id, "/api/labels/" + id, "/api/files/" + id, "/api/admin/links/" + id},
		"POST": {"/api/logout", "/api/password", "/api/totp/start", "/api/totp/enable", "/api/totp/disable", "/api/notes/" + id + "/files/" + id,
			"/api/import", "/api/admin/invites", "/api/admin/users/" + id + "/reset", "/api/admin/users/" + id + "/disabled",
			"/api/admin/users/" + id + "/delete", "/api/admin/backup/run", "/api/admin/backup/key"},
	}
	for m := range maps.Keys(routes) {
		for _, p := range routes[m] {
			a.client("10.0.0.9").want(401, m, p, "{}")
		}
	}
}

func TestForeignHostName(t *testing.T) {
	a := newApp(t)
	for host, want := range map[string]int{
		"notes.test": 200, "NOTES.test:443": 200, "localhost:8080": 200, "127.0.0.1:8080": 200, "[::1]:8080": 200, "notes:8080": 200, "192.168.1.5": 200,
		"evil.example.com": 421, "notes.test.evil.com:8080": 421, "127.0.0.1.evil.com": 421,
	} {
		for _, path := range []string{"/api/status", "/"} {
			req := httptest.NewRequest("GET", path, nil)
			req.Host = host
			w := httptest.NewRecorder()
			a.s.ServeHTTP(w, req)
			if w.Code != want {
				t.Errorf("%s%s: %d, want %d", host, path, w.Code, want)
			}
		}
	}
}

func TestCostlyRequestsAreBounded(t *testing.T) {
	s := slots{used: map[string]int{}}
	var free []func()
	for range perUser {
		release, err := s.take(t.Context(), "a")
		if err != nil {
			t.Fatal(err)
		}
		free = append(free, release)
	}
	full, cancel := context.WithTimeout(t.Context(), 120*time.Millisecond)
	defer cancel()
	if _, err := s.take(full, "a"); err == nil {
		t.Error("one more got in")
	}
	if _, err := s.take(t.Context(), "b"); err != nil {
		t.Errorf("another account has to wait: %v", err)
	}
	time.AfterFunc(80*time.Millisecond, free[0])
	if _, err := s.take(t.Context(), "a"); err != nil {
		t.Errorf("a free place was not used: %v", err)
	}
}
