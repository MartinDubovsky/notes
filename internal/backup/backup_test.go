package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"notes/internal/auth"
	"notes/internal/media"
	"notes/internal/store"
)

type env struct {
	t              *testing.T
	data, dir, uid string
	st             *store.Store
	files          *media.Files
	m              *Manager
	note           *store.Note
	clock          time.Time
}

func setup(t *testing.T) *env {
	e := &env{t: t, data: t.TempDir(), dir: t.TempDir(), uid: auth.NewID(), clock: time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)}
	var err error
	if e.st, err = store.Open(t.Context(), filepath.Join(e.data, "notes.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.st.Close() })
	if e.files, err = media.NewFiles(filepath.Join(e.data, "files"), filepath.Join(e.data, "tmp")); err != nil {
		t.Fatal(err)
	}
	if e.m, err = New(e.dir, e.files.Tmp, e.data, filepath.Join(e.data, "backup.key"), "", e.st, e.files); err != nil {
		t.Fatal(err)
	}
	e.m.now = func() time.Time { return e.clock }
	if err := e.st.CreateFirstUser(t.Context(), &store.User{ID: e.uid, Username: "a", PassHash: "x"}); err != nil {
		t.Fatal(err)
	}
	e.note, err = e.st.PutNote(t.Context(), e.uid, 0, &store.Note{ID: auth.NewID(), Title: "Tajné", Kind: "text", Color: "default", Items: []store.Item{}, Labels: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) attach(content string) string {
	f := &store.File{UserID: e.uid, ID: auth.NewID(), NoteID: e.note.ID, Name: "a.txt"}
	if err := e.files.Save(f, strings.NewReader(content), "", 1<<20); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.st.AddFile(e.t.Context(), f, 1<<30); err != nil {
		e.t.Fatal(err)
	}
	return f.ID
}

func (e *env) run() {
	e.t.Helper()
	if err := e.m.Run(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) sealed() (n int) {
	filepath.WalkDir(filepath.Join(e.m.root(), "files"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func restore(t *testing.T, e *env, key string) (string, *Restored, error) {
	to := t.TempDir()
	r, err := Restore(t.Context(), e.dir, key, "", filepath.Join(to, "notes.db"), filepath.Join(to, "files"), filepath.Join(to, "backup.key"))
	return to, r, err
}

func TestBackupAndRestore(t *testing.T) {
	e := setup(t)
	fid := e.attach("obsah prílohy")
	e.st.CreateSession(t.Context(), auth.HashToken("t"), &store.Session{ID: auth.NewID(), UserID: e.uid})
	epoch, _ := e.st.Epoch(t.Context())
	e.run()

	filepath.WalkDir(e.dir, func(p string, d os.DirEntry, err error) error {
		if b, _ := os.ReadFile(p); strings.Contains(string(b), "Tajné") || strings.Contains(string(b), "obsah") {
			t.Errorf("%s holds plain text", p)
		}
		return nil
	})

	to, r, err := restore(t, e, "# comment\n"+e.m.Key()+"\n")
	if err != nil || r.Files != 1 || len(r.Missing) != 0 {
		t.Fatalf("%+v, %v", r, err)
	}
	if b, _ := os.ReadFile(filepath.Join(to, "files", e.uid, fid)); string(b) != "obsah prílohy" {
		t.Errorf("attachment %q", b)
	}
	st, err := store.Open(t.Context(), filepath.Join(to, "notes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if n, err := st.Note(t.Context(), e.uid, e.note.ID); err != nil || n.Title != "Tajné" || len(n.Files) != 1 {
		t.Errorf("%+v, %v", n, err)
	}
	if ep, _ := st.Epoch(t.Context()); ep == epoch {
		t.Error("the epoch must change")
	}
	if _, _, err := st.SessionUser(t.Context(), auth.HashToken("t"), ""); err == nil {
		t.Error("an old session works after a restore")
	}
	if left, _ := filepath.Glob(filepath.Join(to, "restore-*")); len(left) != 0 {
		t.Error("work directory left behind")
	}
}

func TestRestoreRefusals(t *testing.T) {
	e := setup(t)
	e.run()
	other, _ := age.GenerateX25519Identity()
	if to, _, err := restore(t, e, other.String()); err == nil {
		t.Error("a wrong key was accepted")
	} else if left, _ := os.ReadDir(to); len(left) != 0 {
		t.Error("a failed restore left files behind")
	}
	if _, err := Restore(t.Context(), e.dir, e.m.Key(), "", filepath.Join(e.data, "notes.db"), filepath.Join(e.data, "files"), filepath.Join(e.data, "backup.key")); err == nil {
		t.Error("existing data was overwritten")
	}
}

func TestRestoreReportsDamagedAttachment(t *testing.T) {
	e := setup(t)
	fid := e.attach("x")
	e.run()
	os.WriteFile(filepath.Join(e.m.root(), "files", e.uid, fid+".age"), []byte("damaged"), 0o600)
	if _, r, err := restore(t, e, e.m.Key()); err != nil || len(r.Missing) != 1 {
		t.Errorf("%+v, %v", r, err)
	}
}

func TestRotation(t *testing.T) {
	e := setup(t)
	first := e.attach("one")
	e.run()
	e.attach("two")
	if _, err := e.st.DeleteFile(t.Context(), e.uid, first); err != nil {
		t.Fatal(err)
	}
	for range 400 {
		e.clock = e.clock.Add(24 * time.Hour)
	}
	e.run()
	if n := e.sealed(); n != 2 {
		t.Errorf("%d attachments, want 2 while an old snapshot needs the deleted one", n)
	}
	for range 7 { // seven more months push out the first snapshot
		e.clock = e.clock.AddDate(0, 1, 0)
		e.run()
	}
	if n := e.sealed(); n != 1 {
		t.Errorf("%d attachments, want 1", n)
	}
}

func TestRetained(t *testing.T) {
	var names []string
	day := time.Date(2026, 12, 22, 3, 30, 0, 0, time.UTC)
	for range 400 {
		names = append(names, day.Format(stamp))
		day = day.AddDate(0, 0, -1)
	}
	keep := retained(names)
	if len(keep) < 13 || len(keep) > 17 || !keep[names[0]] || !keep[names[6]] || keep[names[300]] {
		t.Errorf("%d kept", len(keep))
	}
}

func TestPublicKeyOnly(t *testing.T) {
	e := setup(t)
	id, _ := age.GenerateX25519Identity()
	m, err := New(e.dir, e.files.Tmp, e.data, filepath.Join(e.data, "none.key"), id.Recipient().String(), e.st, e.files)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if m.Key() != "" {
		t.Error("a private key appeared")
	}
	if _, _, err := restore(t, e, id.String()); err != nil {
		t.Error(err)
	}
}

func TestUntilNext(t *testing.T) {
	now := time.Date(2026, 5, 1, 4, 0, 0, 0, time.UTC)
	if d := untilNext(now, 3*time.Hour+30*time.Minute); d != 23*time.Hour+30*time.Minute {
		t.Error(d)
	}
	if d := untilNext(now, 5*time.Hour); d != time.Hour {
		t.Error(d)
	}
}
