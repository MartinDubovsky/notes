// Package config reads the settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr            string
	DataDir         string
	BackupDir       string
	PublicURL       *url.URL
	ProxyHops       int
	MaxUpload       int64
	MaxImport       int64
	Quota           int64
	BackupAt        time.Duration // offset from local midnight
	BackupRecipient string
}

// Secure reports whether browsers reach the application over HTTPS.
func (c *Config) Secure() bool { return c.PublicURL.Scheme == "https" }

func (c *Config) DBPath() string       { return filepath.Join(c.DataDir, "notes.db") }
func (c *Config) FilesDir() string     { return filepath.Join(c.DataDir, "files") }
func (c *Config) TmpDir() string       { return filepath.Join(c.DataDir, "tmp") }
func (c *Config) IdentityPath() string { return filepath.Join(c.DataDir, "backup.key") }

func Load() (*Config, error) { return load(os.Getenv) }

func load(getenv func(string) string) (*Config, error) {
	str := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	var errs []error
	num := func(key string, def, min int64) int64 {
		s := str(key, "")
		if s == "" {
			return def
		}
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil || v < min || v > 1<<20 {
			errs = append(errs, fmt.Errorf("%s: %q is not a valid number", key, s))
			return def
		}
		return v
	}

	c := &Config{
		Addr:            str("NOTES_ADDR", ":8080"),
		DataDir:         str("NOTES_DATA", "/data"),
		BackupDir:       str("NOTES_BACKUP", "/backup"),
		ProxyHops:       int(num("NOTES_PROXY_HOPS", 0, 0)),
		MaxUpload:       num("NOTES_MAX_UPLOAD_MB", 100, 1) << 20,
		MaxImport:       num("NOTES_MAX_IMPORT_MB", 2048, 1) << 20,
		Quota:           num("NOTES_QUOTA_MB", 10240, 1) << 20,
		BackupRecipient: str("NOTES_BACKUP_RECIPIENT", ""),
	}

	raw := str("NOTES_PUBLIC_URL", "http://localhost:8080")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.Trim(u.Path, "/") != "" {
		errs = append(errs, fmt.Errorf("NOTES_PUBLIC_URL: %q must look like https://notes.example.com", raw))
		u = &url.URL{Scheme: "http", Host: "localhost"}
	}
	c.PublicURL = &url.URL{Scheme: u.Scheme, Host: u.Host}

	at := str("NOTES_BACKUP_TIME", "03:30")
	t, err := time.Parse("15:04", at)
	if err != nil {
		errs = append(errs, fmt.Errorf("NOTES_BACKUP_TIME: %q must look like 03:30", at))
	}
	c.BackupAt = time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute

	return c, errors.Join(errs...)
}
