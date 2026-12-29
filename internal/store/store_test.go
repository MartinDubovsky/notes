package store

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"notes/internal/auth"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "a b%?.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func user(t *testing.T, s *Store, name string) string {
	t.Helper()
	l := &Link{ID: auth.NewID()}
	if err := s.CreateLink(t.Context(), auth.HashToken(auth.NewToken()), l, time.Hour); err != nil {
		t.Fatal(err)
	}
	u := &User{ID: auth.NewID(), Username: name, PassHash: "x"}
	if err := s.AcceptInvite(t.Context(), l.ID, u); err != nil {
		t.Fatal(err)
	}
	return u.ID
}

func note(id, title string) *Note {
	return &Note{ID: id, Title: title, Kind: "text", Color: "default", Items: []Item{}, Labels: []string{}, CreatedAt: 5}
}

func TestReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "n.db")
	s, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	e1, _ := s.Epoch(t.Context())
	s.Close()
	s, err = Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if e2, _ := s.Epoch(t.Context()); e1 == "" || e1 != e2 {
		t.Errorf("epoch %q then %q", e1, e2)
	}
}

func TestPutNoteConflict(t *testing.T) {
	s, ctx := open(t), t.Context()
	u := user(t, s, "a")
	id := auth.NewID()
	n, err := s.PutNote(ctx, u, 0, note(id, "one"))
	if err != nil || n.Rev != 1 {
		t.Fatalf("%+v, %v", n, err)
	}
	if n, err = s.PutNote(ctx, u, 1, note(id, "two")); err != nil || n.Rev != 2 || n.CreatedAt != 5 {
		t.Fatalf("%+v, %v", n, err)
	}
	if n, err = s.PutNote(ctx, u, 1, note(id, "two")); err != nil || n.Rev != 2 {
		t.Fatalf("a retry with the same content must succeed: %+v, %v", n, err)
	}
	n, err = s.PutNote(ctx, u, 1, note(id, "three"))
	if !errors.Is(err, ErrConflict) || n.Title != "two" {
		t.Fatalf("stale write: %+v, %v", n, err)
	}
	if _, _, err := s.DeleteNote(ctx, u, id, 1); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale delete: %v", err)
	}
	if _, _, err := s.DeleteNote(ctx, u, id, 2); err != nil {
		t.Fatal(err)
	}
	if n, err = s.PutNote(ctx, u, 3, note(id, "four")); !errors.Is(err, ErrConflict) || !n.Deleted {
		t.Fatalf("write to a deleted note: %+v, %v", n, err)
	}
}

func TestUsersAreIsolated(t *testing.T) {
	s, ctx := open(t), t.Context()
	a, b := user(t, s, "a"), user(t, s, "b")
	id := auth.NewID()
	s.PutNote(ctx, a, 0, note(id, "secret"))
	if _, err := s.Note(ctx, b, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("b reads the note of a: %v", err)
	}
	if n, err := s.PutNote(ctx, b, 0, note(id, "own")); err != nil || n.Rev != 1 {
		t.Errorf("the same id must be free for b: %v", err)
	}
	if n, _ := s.Note(ctx, a, id); n.Title != "secret" {
		t.Error("b changed the note of a")
	}
	if err := s.DeleteUser(ctx, a); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.Note(ctx, b, id); n == nil || n.Title != "own" {
		t.Error("deleting a touched b")
	}
}

func TestChanges(t *testing.T) {
	s, ctx := open(t), t.Context()
	u := user(t, s, "a")
	ids := []string{auth.NewID(), auth.NewID(), auth.NewID()}
	for _, id := range ids {
		s.PutNote(ctx, u, 0, note(id, id))
	}
	s.PutLabel(ctx, u, &Label{ID: auth.NewID(), Name: "práca"})
	seen, since := map[string]int{}, int64(0)
	for range 5 {
		c, err := s.Changes(ctx, u, since, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range c.Notes {
			seen[n.ID]++
		}
		since = c.Seq
		if !c.More {
			break
		}
	}
	if len(seen) != 3 {
		t.Fatalf("saw %d notes", len(seen))
	}
	s.DeleteNote(ctx, u, ids[0], 1)
	c, _ := s.Changes(ctx, u, since, 100)
	if len(c.Notes) != 1 || !c.Notes[0].Deleted || c.Notes[0].Title != "" || len(c.Labels) != 0 {
		t.Errorf("after a delete: %+v", c)
	}
}

func TestHugeNotesComeInParts(t *testing.T) {
	s, ctx := open(t), t.Context()
	u := user(t, s, "a")
	for range 50 {
		n := note(auth.NewID(), "x")
		n.Body = strings.Repeat("a", 200_000)
		if _, err := s.PutNote(ctx, u, 0, n); err != nil {
			t.Fatal(err)
		}
	}
	total, since, parts := 0, int64(0), 0
	for more := true; more; parts++ {
		c, err := s.Changes(ctx, u, since, 500)
		if err != nil {
			t.Fatal(err)
		}
		if len(c.Notes) > 25 {
			t.Fatalf("%d notes in one answer", len(c.Notes))
		}
		total, since, more = total+len(c.Notes), c.Seq, c.More
	}
	if total != 50 || parts < 2 {
		t.Errorf("%d notes in %d parts", total, parts)
	}
}

func TestFilesQuotaAndTrash(t *testing.T) {
	s, ctx := open(t), t.Context()
	u := user(t, s, "a")
	id := auth.NewID()
	s.PutNote(ctx, u, 0, note(id, "x"))
	f := &File{UserID: u, ID: auth.NewID(), NoteID: id, Name: "a", Size: 60}
	n, err := s.AddFile(ctx, f, 100)
	if err != nil || len(n.Files) != 1 || n.Rev != 1 {
		t.Fatalf("%+v, %v", n, err)
	}
	if _, err := s.AddFile(ctx, f, 100); !errors.Is(err, ErrExists) {
		t.Errorf("same id twice: %v", err)
	}
	if _, err := s.AddFile(ctx, &File{UserID: u, ID: auth.NewID(), NoteID: id, Size: 50}, 100); !errors.Is(err, ErrQuota) {
		t.Errorf("over quota: %v", err)
	}
	old := note(id, "x")
	old.TrashedAt = 1000
	s.PutNote(ctx, u, 1, old)
	files, err := s.PurgeTrash(ctx, 2000)
	if err != nil || len(files) != 1 || files[0].ID != f.ID {
		t.Fatalf("purge: %v, %v", files, err)
	}
	if n, _ := s.Note(ctx, u, id); !n.Deleted {
		t.Error("the note is still there")
	}
}

func TestLinksAreSingleUse(t *testing.T) {
	s, ctx := open(t), t.Context()
	l := &Link{ID: auth.NewID()}
	s.CreateLink(ctx, auth.HashToken("t"), l, time.Hour)
	if err := s.AcceptInvite(ctx, l.ID, &User{ID: auth.NewID(), Username: "a"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AcceptInvite(ctx, l.ID, &User{ID: auth.NewID(), Username: "b"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("second use: %v", err)
	}
	old := &Link{ID: auth.NewID()}
	s.CreateLink(ctx, auth.HashToken("old"), old, -time.Second)
	if _, err := s.LinkByToken(ctx, auth.HashToken("old")); !errors.Is(err, ErrNotFound) {
		t.Errorf("expired link: %v", err)
	}
}

func TestSecondFirstUserIsRefused(t *testing.T) {
	s := open(t)
	if err := s.CreateFirstUser(t.Context(), &User{ID: auth.NewID(), Username: "a"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateFirstUser(t.Context(), &User{ID: auth.NewID(), Username: "b"}); !errors.Is(err, ErrExists) {
		t.Errorf("%v", err)
	}
}

func TestTextLimits(t *testing.T) {
	text, rows, tags, stored := maxText, maxRows, maxTags, maxStored
	t.Cleanup(func() { maxText, maxRows, maxTags, maxStored = text, rows, tags, stored })
	maxText, maxRows, maxTags, maxStored = 1000, 3, 1, 1
	s, ctx := open(t), t.Context()
	u, other := user(t, s, "a"), user(t, s, "b")
	id := auth.NewID()
	if _, err := s.PutNote(ctx, u, 0, note(id, strings.Repeat("x", 900))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutNote(ctx, u, 1, note(id, strings.Repeat("x", 1100))); !errors.Is(err, ErrQuota) {
		t.Errorf("longer: %v", err)
	}
	if n, _ := s.Note(ctx, u, id); n.Rev != 1 || len(n.Title) != 900 {
		t.Error("a refused change was kept")
	}
	if _, err := s.Import(ctx, u, nil, []*Note{note(auth.NewID(), strings.Repeat("x", 200))}, nil); !errors.Is(err, ErrQuota) {
		t.Errorf("import: %v", err)
	}
	maxText = 500
	if _, err := s.PutNote(ctx, u, 1, note(id, strings.Repeat("x", 800))); err != nil {
		t.Errorf("shorter must work even over the limit: %v", err)
	}
	if _, err := s.PutNote(ctx, other, 0, note(id, "x")); err != nil {
		t.Errorf("another account: %v", err)
	}
	maxText = 1000
	for i := range 3 {
		if _, err := s.PutNote(ctx, u, 0, note(auth.NewID(), "x")); errors.Is(err, ErrQuota) != (i == 2) {
			t.Errorf("note %d: %v", i, err)
		}
	}
	for i := range 2 {
		if err := s.PutLabel(ctx, u, &Label{ID: auth.NewID(), Name: "x"}); errors.Is(err, ErrQuota) != (i == 1) {
			t.Errorf("label %d: %v", i, err)
		}
		if _, err := s.AddFile(ctx, &File{UserID: u, ID: auth.NewID(), NoteID: id}, 100); errors.Is(err, ErrQuota) != (i == 1) {
			t.Errorf("file %d: %v", i, err)
		}
	}
}

func TestPasswordChangeCancelsResetLinks(t *testing.T) {
	s, ctx := open(t), t.Context()
	u := user(t, s, "a")
	for name, act := range map[string]func() error{
		"password": func() error { return s.SetPassword(ctx, u, "y", "") },
		"disable":  func() error { return s.SetDisabled(ctx, u, true) },
	} {
		if err := s.CreateLink(ctx, auth.HashToken(name), &Link{ID: auth.NewID(), UserID: u}, time.Hour); err != nil {
			t.Fatal(err)
		}
		if err := act(); err != nil {
			t.Fatal(err)
		}
		if _, err := s.LinkByToken(ctx, auth.HashToken(name)); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: the link still works, %v", name, err)
		}
	}
}
