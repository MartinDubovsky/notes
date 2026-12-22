package media

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"notes/internal/auth"
	"notes/internal/store"
)

var ErrTooLarge = errors.New("file is too large")

// Files is the directory of attachments: <dir>/<user>/<file> and <file>.t for the thumbnail.
type Files struct{ Dir, Tmp string }

func NewFiles(dir, tmp string) (*Files, error) {
	if err := os.RemoveAll(tmp); err != nil { // left over from an interrupted run
		return nil, err
	}
	for _, d := range []string{dir, tmp} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	return &Files{dir, tmp}, nil
}

func (f *Files) Path(userID, id string) string {
	if !auth.ValidID(userID) || !auth.ValidID(id) {
		panic("media: unchecked id")
	}
	return filepath.Join(f.Dir, userID, id)
}

func (f *Files) ThumbPath(userID, id string) string { return f.Path(userID, id) + ".t" }

// Save reads at most limit bytes into place and fills in what it learned about them.
// Nothing stays on disk when it fails.
func (f *Files) Save(rec *store.File, r io.Reader, declared string, limit int64) (err error) {
	tmp, err := os.CreateTemp(f.Tmp, "in-*")
	if err != nil {
		return err
	}
	final := f.Path(rec.UserID, rec.ID)
	defer func() {
		tmp.Close()
		os.Remove(tmp.Name())
		if err != nil {
			f.Remove(rec.UserID, rec.ID)
		}
	}()
	n, err := io.Copy(tmp, io.LimitReader(r, limit+1))
	if err != nil {
		return err
	}
	if n > limit {
		return ErrTooLarge
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	head := make([]byte, 512)
	hn, err := tmp.ReadAt(head, 0)
	if err != nil && err != io.EOF {
		return err
	}
	rec.Size = n
	rec.Name = CleanName(rec.Name)
	rec.Mime, rec.Kind = Sniff(head[:hn], declared, rec.Name)
	if err := os.MkdirAll(filepath.Dir(final), 0o700); err != nil {
		return err
	}
	if rec.Kind == KindImage {
		if _, err := tmp.Seek(0, io.SeekStart); err != nil {
			return err
		}
		p, perr := inspect(tmp)
		rec.Width, rec.Height = p.width, p.height
		if perr == nil {
			if err := os.WriteFile(final+".t", p.thumb, 0o600); err != nil {
				return err
			}
			rec.Thumb = true
		}
	}
	return os.Rename(tmp.Name(), final)
}

func (f *Files) Remove(userID, id string) {
	os.Remove(f.Path(userID, id))
	os.Remove(f.ThumbPath(userID, id))
}

// Rethumb makes the thumbnail of a stored picture again. Backups leave thumbnails out.
func (f *Files) Rethumb(userID, id string) error {
	in, err := os.Open(f.Path(userID, id))
	if err != nil {
		return err
	}
	defer in.Close()
	p, err := inspect(in)
	if err != nil {
		return err
	}
	return os.WriteFile(f.ThumbPath(userID, id), p.thumb, 0o600)
}

func (f *Files) RemoveAll(files []store.File) {
	for _, x := range files {
		f.Remove(x.UserID, x.ID)
	}
}

func (f *Files) RemoveUser(userID string) error {
	if !auth.ValidID(userID) {
		panic("media: unchecked id")
	}
	return os.RemoveAll(filepath.Join(f.Dir, userID))
}

// Sweep removes files the database does not know, once they are a day old.
func (f *Files) Sweep(known []store.File) error {
	keep := make(map[string]bool, len(known))
	for _, k := range known {
		keep[k.UserID+"/"+k.ID] = true
	}
	return filepath.WalkDir(f.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(f.Dir, p)
		if keep[strings.TrimSuffix(filepath.ToSlash(rel), ".t")] {
			return nil
		}
		if info, err := d.Info(); err != nil || time.Since(info.ModTime()) < 24*time.Hour {
			return nil
		}
		return os.Remove(p)
	})
}

// CleanName keeps the last path element and drops characters that confuse people or file systems.
func CleanName(name string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == utf8.RuneError || strings.ContainsRune(`<>:"/|?*`, r) {
			return -1
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	if r := []rune(name); len(r) > 150 {
		ext := []rune(path.Ext(name))
		if len(ext) > 12 {
			ext = nil
		}
		name = string(r[:150-len(ext)]) + string(ext)
	}
	if name == "" {
		return "file"
	}
	return name
}
