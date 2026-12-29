package config

import (
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoad(t *testing.T) {
	c, err := load(env(map[string]string{"NOTES_PUBLIC_URL": "https://notes.example.com/", "NOTES_BACKUP_TIME": "04:15", "NOTES_MAX_UPLOAD_MB": "5"}))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Secure() || c.PublicURL.String() != "https://notes.example.com" {
		t.Errorf("public URL = %v", c.PublicURL)
	}
	if c.BackupAt != 4*time.Hour+15*time.Minute || c.MaxUpload != 5<<20 {
		t.Errorf("got %v, %v", c.BackupAt, c.MaxUpload)
	}
}

func TestLoadRejectsBadValues(t *testing.T) {
	for _, m := range []map[string]string{
		{"NOTES_PUBLIC_URL": "notes.example.com"},
		{"NOTES_PUBLIC_URL": "https://example.com/notes"},
		{"NOTES_BACKUP_TIME": "25:00"},
		{"NOTES_MAX_UPLOAD_MB": "-1"},
		{"NOTES_PROXY_HOPS": "x"},
	} {
		if _, err := load(env(m)); err == nil {
			t.Errorf("%v was accepted", m)
		}
	}
}
