package server

import (
	"bytes"
	"compress/gzip"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

type asset struct {
	mime      string
	raw, gzip []byte
}

type static struct {
	assets map[string]asset
	csp    string
}

// newStatic loads the client into memory. Requests are looked up in that map, never on a disk.
func newStatic(web fs.FS, csp string) (*static, error) {
	s := &static{map[string]asset{}, csp}
	return s, fs.WalkDir(web, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(path.Base(p), ".") {
			return err
		}
		b, err := fs.ReadFile(web, p)
		if err != nil {
			return err
		}
		a := asset{mime: contentType(p), raw: b}
		if !strings.HasPrefix(a.mime, "image/png") && !strings.HasPrefix(a.mime, "font/") {
			var buf bytes.Buffer
			z, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
			z.Write(b)
			z.Close()
			if buf.Len() < len(b) {
				a.gzip = buf.Bytes()
			}
		}
		s.assets["/"+p] = a
		return nil
	})
}

func contentType(p string) string {
	switch path.Ext(p) { // fixed, because the system table is missing in the container
	case ".html":
		return "text/html; charset=utf-8"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".webmanifest":
		return "application/manifest+json"
	case ".woff2":
		return "font/woff2"
	case ".svg":
		return "image/svg+xml"
	}
	if m := mime.TypeByExtension(path.Ext(p)); m != "" {
		return m
	}
	return "application/octet-stream"
}

func (s *static) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "405", http.StatusMethodNotAllowed)
		return
	}
	p := r.URL.Path
	if p == "/" {
		p = "/index.html"
	}
	a, ok := s.assets[p]
	if !ok {
		http.Error(w, "404", http.StatusNotFound)
		return
	}
	h := w.Header()
	h.Set("Content-Type", a.mime)
	h.Set("Vary", "Accept-Encoding")
	if p != "/index.html" && strings.HasPrefix(p, "/assets/") { // the name holds a hash of the content
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	if strings.HasPrefix(a.mime, "text/html") || p == "/sw.js" {
		h.Set("Content-Security-Policy", s.csp)
	}
	b := a.raw
	if a.gzip != nil && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		b = a.gzip
	}
	w.Write(b)
}
