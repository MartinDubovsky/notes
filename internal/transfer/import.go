package transfer

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"math"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"notes/internal/auth"
	"notes/internal/media"
	"notes/internal/store"
)

var (
	ErrNotZip  = errors.New("not a ZIP file")
	ErrNoNotes = errors.New("no notes found")
	errIndex   = errors.New("not an export of this application")
)

const (
	maxEntries   = 200_000
	maxNoteJSON  = 8 << 20
	maxIndexJSON = 128 << 20
	maxAllJSON   = 128 << 20
	maxDirectory = 48 << 20 // bytes of the table of contents in a ZIP
	maxAttached  = 1_000    // attachments of one note
)

// boundedReader stops reading after left bytes. A ZIP may list tens of millions of entries, which would all go to memory.
type boundedReader struct {
	io.ReaderAt
	left int64
}

func (b *boundedReader) ReadAt(p []byte, off int64) (int, error) {
	if b.left -= int64(len(p)); b.left < 0 {
		return 0, ErrNotZip
	}
	return b.ReaderAt.ReadAt(p, off)
}

type Limits struct{ File, Quota int64 }

type Report struct {
	Source    string   `json:"source"` // "keep" or "notes"
	Notes     int      `json:"notes"`
	Files     int      `json:"files"`
	Labels    int      `json:"labels"`
	Skipped   int      `json:"skipped"`
	Failed    int      `json:"failed"`
	Missing   []string `json:"missing"`
	OverQuota bool     `json:"overQuota"`
}

// pending is an attachment waiting for its note to be stored.
type pending struct {
	noteID, id, name, mime string
	entry                  *zip.File
}

type importer struct {
	report Report
	labels []store.Label
	byName map[string]string // lower-case name to id
	notes  []*store.Note
	files  []pending
}

// Import reads a Google Takeout archive or this application's own export. It never writes under a name from the archive.
func Import(ctx context.Context, st *store.Store, files *media.Files, userID string, r io.ReaderAt, size int64, lim Limits) (*Report, error) {
	bounded := &boundedReader{r, maxDirectory}
	z, err := zip.NewReader(bounded, size)
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return nil, ErrNotZip
	}
	if len(z.File) > maxEntries {
		return nil, ErrNotZip
	}
	bounded.left = math.MaxInt64
	existing, err := st.Labels(ctx, userID)
	if err != nil {
		return nil, err
	}
	byName := map[string]string{}
	for _, l := range existing {
		byName[strings.ToLower(l.Name)] = l.ID
	}
	im := &importer{byName: maps.Clone(byName), report: Report{Missing: []string{}}}
	if f := findIndex(z); f != nil && im.own(f, z) == nil {
		im.report.Source = "notes"
	} else {
		*im = importer{byName: byName, report: Report{Missing: []string{}}}
		im.report.Source = "keep"
		im.keep(z)
	}
	if len(im.notes) == 0 {
		return nil, ErrNoNotes
	}

	added, err := st.Import(ctx, userID, im.labels, im.notes, func(id string) string { return derive(id) })
	if err != nil {
		return nil, err
	}
	rep := &im.report
	rep.Notes, rep.Labels = len(added), len(im.labels)
	rep.Skipped = len(im.notes) - len(added)
	tried := uint64(0)
	for _, p := range im.files {
		noteID, ok := added[p.noteID]
		if !ok {
			continue
		}
		// Damaged entries do not count towards the quota, but they must not keep the server busy for ever either.
		if tried += p.entry.UncompressedSize64; tried > uint64(lim.Quota) {
			rep.OverQuota = true
		}
		if rep.OverQuota {
			im.missing(p.name)
			continue
		}
		p.noteID = noteID
		switch err := storeFile(ctx, st, files, userID, p, lim); {
		case err == nil:
			rep.Files++
		case errors.Is(err, store.ErrQuota):
			rep.OverQuota = true
			im.missing(p.name)
		default:
			slog.Warn("import: attachment skipped", "error", err)
			im.missing(p.name)
		}
	}
	return rep, nil
}

func (im *importer) missing(name string) {
	if len(im.report.Missing) < 100 {
		im.report.Missing = append(im.report.Missing, media.CleanName(name))
	}
}

func storeFile(ctx context.Context, st *store.Store, files *media.Files, userID string, p pending, lim Limits) error {
	if p.entry.UncompressedSize64 > uint64(lim.File) {
		return media.ErrTooLarge
	}
	if _, err := st.File(ctx, userID, p.id); err == nil {
		p.id = auth.NewID()
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	in, err := p.entry.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	rec := &store.File{UserID: userID, ID: p.id, NoteID: p.noteID, Name: p.name}
	if err := files.Save(rec, in, p.mime, int64(p.entry.UncompressedSize64)); err != nil {
		return err
	}
	if _, err := st.AddFile(ctx, rec, lim.Quota); err != nil {
		files.Remove(userID, p.id)
		return err
	}
	return nil
}

func derive(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:16])
}

func readJSON(f *zip.File, limit int64, v any) error {
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return err
	}
	if int64(len(b)) > limit {
		return media.ErrTooLarge
	}
	return json.Unmarshal(b, v)
}

func findIndex(z *zip.Reader) *zip.File {
	for _, f := range z.File {
		if f.Name == indexName {
			return f
		}
	}
	return nil
}

// readIndex takes notes.json apart piece by piece: a tiny archive can hold millions of empty notes.
// It calls label and note for each element, and note with nil for one that is too large.
func readIndex(r io.Reader, label func(*store.Label), note func(*store.Note)) error {
	d := json.NewDecoder(io.LimitReader(r, maxIndexJSON))
	each := func(f func(json.RawMessage) error) error {
		t, err := d.Token()
		if err == nil && t == nil { // null, from an account without labels
			return nil
		}
		if err != nil || t != json.Delim('[') {
			return errors.Join(errIndex, err)
		}
		for n := 0; d.More(); n++ {
			var raw json.RawMessage
			if err := d.Decode(&raw); err != nil {
				return err
			}
			if n >= maxEntries {
				return errIndex
			}
			if err := f(raw); err != nil {
				return err
			}
		}
		_, err = d.Token()
		return err
	}
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return errors.Join(errIndex, err)
	}
	app, version := "", 0
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return err
		}
		if (key == "labels" || key == "notes") && (app != appName || version != appVersion) {
			return errIndex
		}
		switch key {
		case "app":
			err = d.Decode(&app)
		case "version":
			err = d.Decode(&version)
		case "labels":
			err = each(func(raw json.RawMessage) error {
				var l store.Label
				if len(raw) > 4<<10 {
					return errIndex
				}
				err := json.Unmarshal(raw, &l)
				label(&l)
				return err
			})
		case "notes":
			err = each(func(raw json.RawMessage) error {
				if len(raw) > maxNoteJSON {
					note(nil)
					return nil
				}
				var n store.Note
				if err := json.Unmarshal(raw, &n); err != nil {
					return err
				}
				note(&n)
				return nil
			})
		default:
			var skip json.RawMessage
			err = d.Decode(&skip)
		}
		if err != nil {
			return err
		}
	}
	_, err := d.Token()
	return err
}

// label returns the id for a name, which it creates when the user has no such label yet.
func (im *importer) label(name string) string {
	name, ok := store.CleanLabel(name)
	if !ok {
		return ""
	}
	key := strings.ToLower(name)
	if im.byName[key] == "" {
		im.byName[key] = auth.NewID()
		im.labels = append(im.labels, store.Label{ID: im.byName[key], Name: name})
	}
	return im.byName[key]
}

func (im *importer) add(n *store.Note) bool {
	n.Files = []store.File{}
	if n.Normalize(auth.ValidID) != nil {
		im.report.Failed++
		return false
	}
	im.notes = append(im.notes, n)
	return true
}

func (im *importer) own(file *zip.File, z *zip.Reader) error {
	entries := map[string]*zip.File{}
	for _, f := range z.File {
		entries[f.Name] = f
	}
	r, err := file.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	names := map[string]string{}
	return readIndex(r, func(l *store.Label) { names[l.ID] = l.Name }, func(n *store.Note) {
		if n == nil || len(n.Files) > maxAttached {
			im.report.Failed++
			return
		}
		attached := n.Files
		var labels []string
		for _, l := range n.Labels {
			if id := im.label(names[l]); id != "" {
				labels = append(labels, id)
			}
		}
		n.Labels = labels
		if !im.add(n) {
			return
		}
		for i := range attached {
			f := &attached[i]
			e := entries[filePath(f)]
			if e == nil || !auth.ValidID(f.ID) {
				im.missing(f.Name)
				continue
			}
			im.files = append(im.files, pending{n.ID, f.ID, f.Name, f.Mime, e})
		}
	})
}

type keepNote struct {
	Color       string `json:"color"`
	IsTrashed   *bool  `json:"isTrashed"`
	IsPinned    bool   `json:"isPinned"`
	IsArchived  bool   `json:"isArchived"`
	Title       string `json:"title"`
	TextContent string `json:"textContent"`
	Edited      int64  `json:"userEditedTimestampUsec"`
	Created     int64  `json:"createdTimestampUsec"`
	List        []struct {
		Text      string `json:"text"`
		IsChecked bool   `json:"isChecked"`
	} `json:"listContent"`
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
	Attachments []struct {
		FilePath string `json:"filePath"`
		Mime     string `json:"mimetype"`
	} `json:"attachments"`
	Annotations []struct {
		Source string `json:"source"`
		URL    string `json:"url"`
	} `json:"annotations"`
}

var keepColors = map[string]string{"RED": "red", "ORANGE": "orange", "YELLOW": "yellow", "GREEN": "green", "TEAL": "teal",
	"BLUE": "blue", "CERULEAN": "blue", "PURPLE": "purple", "PINK": "pink", "BROWN": "brown", "GRAY": "gray"}

func (im *importer) keep(z *zip.Reader) {
	entries, stems := map[string]*zip.File{}, map[string]*zip.File{}
	for _, f := range z.File {
		name := strings.ToLower(f.Name)
		entries[name] = f
		if ext := path.Ext(name); ext != ".json" && ext != ".html" {
			stems[strings.TrimSuffix(name, ext)] = f
		}
	}
	seen := map[string]bool{}
	var total uint64
	for _, f := range z.File {
		if !strings.EqualFold(path.Ext(f.Name), ".json") || f.UncompressedSize64 > maxNoteJSON {
			continue
		}
		if total += f.UncompressedSize64; total > maxAllJSON {
			break
		}
		var k keepNote
		if readJSON(f, maxNoteJSON, &k) != nil || k.IsTrashed == nil || k.Created == 0 && k.Edited == 0 {
			continue // another Google product or a settings file
		}
		if k.Created == 0 {
			k.Created = k.Edited
		}
		id := derive("keep", strconv.FormatInt(k.Created, 10))
		if seen[id] {
			id = derive("keep", strconv.FormatInt(k.Created, 10), path.Base(f.Name))
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		n := im.convert(id, &k)
		if !im.add(n) {
			continue
		}
		for i, a := range k.Attachments[:min(len(k.Attachments), maxAttached)] {
			full := strings.ToLower(path.Join(path.Dir(f.Name), path.Base(a.FilePath)))
			e := entries[full]
			if e == nil { // Takeout often says .jpeg and ships .jpg
				e = stems[strings.TrimSuffix(full, path.Ext(full))]
			}
			if e == nil {
				im.missing(a.FilePath)
				continue
			}
			im.files = append(im.files, pending{id, derive(id, strconv.Itoa(i), a.FilePath), path.Base(e.Name), a.Mime, e})
		}
	}
}

func (im *importer) convert(id string, k *keepNote) *store.Note {
	n := &store.Note{ID: id, Title: k.Title, Body: k.TextContent, Kind: "text", Color: keepColors[strings.ToUpper(k.Color)],
		Pinned: k.IsPinned, Archived: k.IsArchived, CreatedAt: k.Created / 1000, UpdatedAt: max(k.Edited, k.Created) / 1000}
	n.Position = float64(n.CreatedAt)
	if n.Color == "" {
		n.Color = "default"
	}
	if *k.IsTrashed {
		n.TrashedAt = time.Now().UnixMilli()
	}
	if utf8.RuneCountInString(n.Title) > 1000 {
		n.Body = strings.TrimSpace(n.Title + "\n\n" + n.Body)
		n.Title = string([]rune(n.Title)[:1000])
	}
	if len(k.List) > 0 {
		n.Kind = "list"
		for i, it := range k.List {
			n.Items = append(n.Items, store.Item{ID: derive(id, "item", strconv.Itoa(i)), Text: it.Text, Checked: it.IsChecked})
		}
	}
	for _, l := range k.Labels {
		if lid := im.label(l.Name); lid != "" {
			n.Labels = append(n.Labels, lid)
		}
	}
	for _, a := range k.Annotations {
		if a.Source == "WEBLINK" && a.URL != "" && !strings.Contains(n.Body, a.URL) && !inItems(n.Items, a.URL) {
			n.Body = strings.TrimSpace(n.Body + "\n" + a.URL)
		}
	}
	return n
}

func inItems(items []store.Item, s string) bool {
	for _, it := range items {
		if strings.Contains(it.Text, s) {
			return true
		}
	}
	return false
}
