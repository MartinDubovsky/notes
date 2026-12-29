package transfer

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"notes/internal/auth"
	"notes/internal/media"
	"notes/internal/store"
)

type env struct {
	t     *testing.T
	st    *store.Store
	files *media.Files
}

func newEnv(t *testing.T) *env {
	d := t.TempDir()
	st, err := store.Open(t.Context(), filepath.Join(d, "n.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	f, err := media.NewFiles(filepath.Join(d, "files"), filepath.Join(d, "tmp"))
	if err != nil {
		t.Fatal(err)
	}
	return &env{t, st, f}
}

func (e *env) user(name string) string {
	l := &store.Link{ID: auth.NewID()}
	e.st.CreateLink(e.t.Context(), auth.HashToken(name), l, time.Hour)
	u := &store.User{ID: auth.NewID(), Username: name}
	if err := e.st.AcceptInvite(e.t.Context(), l.ID, u); err != nil {
		e.t.Fatal(err)
	}
	return u.ID
}

func (e *env) load(user string, b []byte) (*Report, error) {
	return Import(e.t.Context(), e.st, e.files, user, bytes.NewReader(b), int64(len(b)), Limits{File: 1 << 20, Quota: 1 << 24})
}

func (e *env) notes(user string) map[string]*store.Note {
	m := map[string]*store.Note{}
	if err := e.st.EachNote(e.t.Context(), user, func(n *store.Note) error { m[n.Title] = n; return nil }); err != nil {
		e.t.Fatal(err)
	}
	return m
}

func pack(t *testing.T, files map[string]string) []byte {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, files[name])
	}
	z.Close()
	return buf.Bytes()
}

func pic() string {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 3)))
	return b.String()
}

func takeout(t *testing.T) []byte {
	return pack(t, map[string]string{
		"Takeout/Keep/Nákup.json": `{"color":"GREEN","isTrashed":false,"isPinned":true,"isArchived":false,"title":"Nákup",
			"userEditedTimestampUsec":1700000001000000,"createdTimestampUsec":1700000000000000,
			"listContent":[{"textHtml":"<p>x</p>","text":"mlieko","isChecked":true},{"text":"chlieb","isChecked":false}],
			"labels":[{"name":"Domov"},{"name":"práca"}]}`,
		"Takeout/Keep/Foto.json": `{"color":"CERULEAN","isTrashed":false,"isPinned":false,"isArchived":true,"title":"Foto","textContent":"pozri",
			"userEditedTimestampUsec":1600000001000000,"createdTimestampUsec":1600000000000000,
			"attachments":[{"filePath":"abc.jpeg","mimetype":"image/jpeg"},{"filePath":"nie.je.png","mimetype":"image/png"}],
			"annotations":[{"source":"WEBLINK","url":"https://example.com/a"}],"labels":[{"name":"DOMOV"}]}`,
		"Takeout/Keep/abc.jpg":      pic(),
		"Takeout/Keep/Kos.json":     `{"color":"DEFAULT","isTrashed":true,"title":"Kôš","textContent":"","createdTimestampUsec":1500000000000000}`,
		"Takeout/Keep/Nákup.html":   "<html>",
		"Takeout/Keep/Labels.txt":   "Domov",
		"Takeout/Iné/settings.json": `{"title":"not a note"}`,
		"../../evil.json":           `{"isTrashed":false,"title":"Únik","createdTimestampUsec":1400000000000000,"attachments":[{"filePath":"../../../etc/passwd"}]}`,
	})
}

func TestKeep(t *testing.T) {
	e := newEnv(t)
	u := e.user("a")
	e.st.PutLabel(t.Context(), u, &store.Label{ID: auth.NewID(), Name: "Domov"})
	rep, err := e.load(u, takeout(t))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Source != "keep" || rep.Notes != 4 || rep.Files != 1 || rep.Labels != 1 || rep.Failed != 0 || len(rep.Missing) != 2 {
		t.Errorf("%+v", rep)
	}
	n := e.notes(u)
	shop := n["Nákup"]
	if shop.Kind != "list" || len(shop.Items) != 2 || !shop.Items[0].Checked || shop.Items[1].Text != "chlieb" ||
		shop.Color != "green" || !shop.Pinned || len(shop.Labels) != 2 || shop.CreatedAt != 1700000000000 {
		t.Errorf("%+v", shop)
	}
	foto := n["Foto"]
	if !foto.Archived || foto.Color != "blue" || foto.Body != "pozri\nhttps://example.com/a" || len(foto.Files) != 1 || foto.Files[0].Width != 4 {
		t.Errorf("%+v", foto)
	}
	if foto.Labels[0] != shop.Labels[0] {
		t.Error("labels that differ only in case must be one label")
	}
	if n["Kôš"].TrashedAt == 0 {
		t.Error("trash state lost")
	}

	rep, err = e.load(u, takeout(t))
	if err != nil || rep.Notes != 0 || rep.Skipped != 4 || rep.Files != 0 || len(e.notes(u)) != 4 {
		t.Errorf("second import: %+v, %v", rep, err)
	}
}

func TestRoundTrip(t *testing.T) {
	e := newEnv(t)
	a, b := e.user("a"), e.user("b")
	if _, err := e.load(a, takeout(t)); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := Export(t.Context(), e.st, e.files, a, &buf); err != nil {
		t.Fatal(err)
	}
	z, _ := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	var md string
	for _, f := range z.File {
		if strings.HasPrefix(f.Name, "notes/Nákup") {
			r, _ := f.Open()
			x, _ := io.ReadAll(r)
			md = string(x)
		}
	}
	for _, want := range []string{"# Nákup", "- [x] mlieko", "- [ ] chlieb", `tags: ["DOMOV","práca"]`} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}

	rep, err := e.load(b, buf.Bytes())
	if err != nil || rep.Source != "notes" || rep.Notes != 4 || rep.Files != 1 || rep.Labels != 2 {
		t.Fatalf("%+v, %v", rep, err)
	}
	na, nb := e.notes(a), e.notes(b)
	for title, x := range na {
		y := nb[title]
		if y == nil || x.Body != y.Body || len(x.Items) != len(y.Items) || x.Color != y.Color || x.UpdatedAt != y.UpdatedAt || len(x.Labels) != len(y.Labels) {
			t.Errorf("%s: %+v became %+v", title, x, y)
		}
	}
	fa, fb := na["Foto"].Files[0], nb["Foto"].Files[0]
	x, _ := os.ReadFile(e.files.Path(a, fa.ID))
	y, _ := os.ReadFile(e.files.Path(b, fb.ID))
	if len(x) == 0 || !bytes.Equal(x, y) {
		t.Error("the attachment changed")
	}

	// Notes deleted for good come back once, not once for each import.
	foto := na["Foto"]
	e.st.DeleteNote(t.Context(), a, foto.ID, foto.Rev)
	for i, want := range []int{1, 0} {
		if rep, err = e.load(a, buf.Bytes()); err != nil || rep.Notes != want {
			t.Errorf("import %d after a delete: %+v, %v", i, rep, err)
		}
	}
	if len(e.notes(a)["Foto"].Files) != 1 {
		t.Error("attachment did not come back")
	}
}

func TestBadArchives(t *testing.T) {
	e := newEnv(t)
	u := e.user("a")
	if _, err := e.load(u, []byte("not a zip")); !errors.Is(err, ErrNotZip) {
		t.Errorf("%v", err)
	}
	if _, err := e.load(u, pack(t, map[string]string{"a.txt": "x"})); !errors.Is(err, ErrNoNotes) {
		t.Errorf("%v", err)
	}
	big := pack(t, map[string]string{
		"K/a.json": `{"isTrashed":false,"title":"A","createdTimestampUsec":1400000000000000,"attachments":[{"filePath":"b.bin"}]}`,
		"K/b.bin":  strings.Repeat("0", 2<<20),
	})
	rep, err := e.load(u, big)
	if err != nil || rep.Files != 0 || len(rep.Missing) != 1 {
		t.Errorf("%+v, %v", rep, err)
	}
}

// Small archives that used to unfold into gigabytes of memory.
func TestArchiveBombs(t *testing.T) {
	e := newEnv(t)
	u := e.user("a")
	const start = `{"app":"notes","version":1,"labels":[],"notes":[`
	entry := append([]byte("PK\x01\x02"), make([]byte, 42)...)
	count := maxDirectory/len(entry) + 100_000
	end := binary.LittleEndian.AppendUint16([]byte("PK\x05\x06\x00\x00\x00\x00"), uint16(count))
	end = binary.LittleEndian.AppendUint16(end, uint16(count))
	end = binary.LittleEndian.AppendUint32(end, uint32(count*len(entry)))
	end = append(end, 0, 0, 0, 0, 0, 0)
	for name, c := range map[string]struct {
		zip  []byte
		want error
	}{
		"empty notes":   {pack(t, map[string]string{"notes.json": start + strings.Repeat("{},", 2_000_000) + "{}]}"}), ErrNoNotes},
		"empty items":   {pack(t, map[string]string{"notes.json": start + `{"items":[` + strings.Repeat("{},", 4_000_000) + "{}]}]}"}), ErrNoNotes},
		"cut short":     {pack(t, map[string]string{"notes.json": start + `{"id":"`}), ErrNoNotes},
		"other program": {pack(t, map[string]string{"notes.json": `{"app":"x","version":1,"notes":[]}`}), ErrNoNotes},
		"entries":       {append(bytes.Repeat(entry, count), end...), ErrNotZip},
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if _, err := e.load(u, c.zip); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		runtime.ReadMemStats(&after)
		if got := (after.TotalAlloc - before.TotalAlloc) >> 20; got > 600 {
			t.Errorf("%s: allocated %d MB", name, got)
		}
	}
}

// Attachments that fail must not keep an import running without end.
func TestDamagedAttachmentsAreBounded(t *testing.T) {
	e := newEnv(t)
	u := e.user("a")
	var at []string
	files := map[string]string{}
	for i := range 40 {
		name := fmt.Sprintf("%d.bin", i)
		at = append(at, fmt.Sprintf(`{"filePath":%q}`, name))
		files["K/"+name] = strings.Repeat("0", 1<<20)
	}
	files["K/a.json"] = `{"isTrashed":false,"title":"A","createdTimestampUsec":1400000000000000,"attachments":[` + strings.Join(at, ",") + `]}`
	rep, err := e.load(u, pack(t, files)) // 40 MB into a quota of 16
	if err != nil || rep.Files != 16 || !rep.OverQuota || len(rep.Missing) != 24 {
		t.Errorf("%+v, %v", rep, err)
	}
}

func TestExportWithoutLabels(t *testing.T) {
	e := newEnv(t)
	for i, labels := range []string{"null", "[]"} { // the first form comes from earlier versions
		zip := pack(t, map[string]string{"notes.json": `{"app":"notes","version":1,"exportedAt":"2026-12-22T00:00:00Z","labels":` + labels +
			`,"notes":[{"id":"` + auth.NewID() + `","title":"A","kind":"text","color":"default","files":[]}]}`})
		if rep, err := e.load(e.user(fmt.Sprint("u", i)), zip); err != nil || rep.Notes != 1 || rep.Source != "notes" {
			t.Errorf("labels %s: %+v, %v", labels, rep, err)
		}
	}
}
