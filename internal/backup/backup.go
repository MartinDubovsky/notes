// Package backup writes encrypted snapshots and restores them.
//
// Layout: <dir>/<key fingerprint>/snapshots/<time>.db.age with a <time>.list of the attachments it needs,
// and <dir>/<key fingerprint>/files/<user>/<file>.age. Attachments never change, so each is stored once.
package backup

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"filippo.io/age"

	"notes/internal/auth"
	"notes/internal/media"
	"notes/internal/store"
)

const (
	stamp      = "20060102T150405Z"
	keepDays   = 7
	keepWeeks  = 4
	keepMonths = 6
)

var ErrBusy = errors.New("a backup is already running")

type Manager struct {
	dir       string
	tmp       string
	dataDir   string
	st        *store.Store
	files     *media.Files
	identity  *age.X25519Identity // nil when only the public key is known here
	recipient *age.X25519Recipient
	mu        sync.Mutex
	now       func() time.Time
}

// New uses the given public key, or else the key in keyPath, which it creates on the first run.
func New(dir, tmp, dataDir, keyPath, recipient string, st *store.Store, files *media.Files) (*Manager, error) {
	os.MkdirAll(dir, 0o700) // when this fails, the first backup reports why
	m := &Manager{dir: dir, tmp: tmp, dataDir: dataDir, st: st, files: files, now: time.Now}
	if recipient != "" {
		r, err := age.ParseX25519Recipient(recipient)
		if err != nil {
			return nil, fmt.Errorf("backup public key: %w", err)
		}
		m.recipient = r
		return m, nil
	}
	b, err := os.ReadFile(keyPath)
	if errors.Is(err, fs.ErrNotExist) {
		id, err := age.GenerateX25519Identity()
		if err != nil {
			return nil, err
		}
		b = []byte(id.String() + "\n")
		if err := os.WriteFile(keyPath, b, 0o600); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if m.identity, err = ParseKey(string(b)); err != nil {
		return nil, err
	}
	m.recipient = m.identity.Recipient()
	return m, nil
}

// ParseKey finds the AGE-SECRET-KEY line in text.
func ParseKey(text string) (*age.X25519Identity, error) {
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "AGE-SECRET-KEY-") {
			return age.ParseX25519Identity(line)
		}
	}
	return nil, errors.New("no AGE-SECRET-KEY found")
}

// Key returns the private key, or "" when it is kept elsewhere.
func (m *Manager) Key() string {
	if m.identity == nil {
		return ""
	}
	return m.identity.String()
}

func fingerprint(r *age.X25519Recipient) string {
	h := sha256.Sum256([]byte(r.String()))
	return hex.EncodeToString(h[:6])
}

func (m *Manager) root() string { return filepath.Join(m.dir, fingerprint(m.recipient)) }

type Status struct {
	LastOK    int64  `json:"lastOk"`
	LastError string `json:"lastError"`
	Snapshots int    `json:"snapshots"`
	Size      int64  `json:"size"`
	SameDisk  bool   `json:"sameDisk"`
	HasKey    bool   `json:"hasKey"`
	KeySaved  bool   `json:"keySaved"`
	Running   bool   `json:"running"`
}

func (m *Manager) Status(ctx context.Context) (*Status, error) {
	s := &Status{HasKey: m.identity != nil, SameDisk: sameDisk(m.dir, m.dataDir)}
	last, err := m.st.Meta(ctx, "backup_ok")
	if err != nil {
		return nil, err
	}
	s.LastOK, _ = strconv.ParseInt(last, 10, 64)
	if s.LastError, err = m.st.Meta(ctx, "backup_error"); err != nil {
		return nil, err
	}
	saved, err := m.st.Meta(ctx, "backup_key_shown")
	if err != nil {
		return nil, err
	}
	s.KeySaved = saved == fingerprint(m.recipient) || !s.HasKey
	filepath.WalkDir(m.root(), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				s.Size += info.Size()
			}
			if strings.HasSuffix(p, ".db.age") {
				s.Snapshots++
			}
		}
		return nil
	})
	if m.mu.TryLock() {
		m.mu.Unlock()
	} else {
		s.Running = true
	}
	return s, nil
}

func (m *Manager) MarkKeyShown(ctx context.Context) error {
	return m.st.SetMeta(ctx, "backup_key_shown", fingerprint(m.recipient))
}

func sameDisk(a, b string) bool {
	var x, y syscall.Stat_t
	return syscall.Stat(a, &x) == nil && syscall.Stat(b, &y) == nil && x.Dev == y.Dev
}

// Run makes one backup and records the outcome.
func (m *Manager) Run(ctx context.Context) error {
	if !m.mu.TryLock() {
		return ErrBusy
	}
	defer m.mu.Unlock()
	start := m.now()
	err := m.run(ctx)
	if errors.Is(err, ErrBusy) {
		return err
	}
	msg := ""
	if err != nil {
		msg = err.Error()
		slog.Error("backup failed", "error", err)
	} else {
		slog.Info("backup finished", "took", time.Since(start).Round(time.Millisecond).String())
		if err := m.st.SetMeta(ctx, "backup_ok", strconv.FormatInt(start.UnixMilli(), 10)); err != nil {
			return err
		}
	}
	return errors.Join(err, m.st.SetMeta(ctx, "backup_error", msg))
}

func (m *Manager) run(ctx context.Context) error {
	snaps, fileDir := filepath.Join(m.root(), "snapshots"), filepath.Join(m.root(), "files")
	for _, d := range []string{snaps, fileDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	unlock, err := Lock(filepath.Join(m.dir, "lock"))
	if err != nil {
		return ErrBusy
	}
	defer unlock()

	work, err := os.MkdirTemp(m.tmp, "backup-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	db := filepath.Join(work, "snapshot.db")
	if err := m.st.Snapshot(ctx, db); err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	// The list comes from the snapshot itself, so both always agree.
	list, err := filesIn(ctx, db)
	if err != nil {
		return err
	}
	var lines strings.Builder
	for _, f := range list {
		if err := ctx.Err(); err != nil {
			return err
		}
		rel := f.UserID + "/" + f.ID
		dst := filepath.Join(fileDir, f.UserID, f.ID+".age")
		if _, err := os.Stat(dst); err == nil {
			lines.WriteString(rel + "\n")
			continue
		}
		err := m.seal(m.files.Path(f.UserID, f.ID), dst)
		if errors.Is(err, fs.ErrNotExist) {
			if _, lookup := m.st.File(ctx, f.UserID, f.ID); errors.Is(lookup, store.ErrNotFound) {
				continue // deleted since the snapshot
			}
		}
		if err != nil {
			return fmt.Errorf("attachment %s: %w", f.ID, err)
		}
		lines.WriteString(rel + "\n")
	}
	name := m.now().UTC().Format(stamp)
	if err := writeAtomic(filepath.Join(snaps, name+".list"), strings.NewReader(lines.String())); err != nil {
		return err
	}
	if err := m.seal(db, filepath.Join(snaps, name+".db.age")); err != nil {
		return err
	}
	return m.prune(snaps, fileDir)
}

func filesIn(ctx context.Context, db string) ([]store.File, error) {
	s, err := store.Open(ctx, db)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	if err := s.Check(ctx); err != nil {
		return nil, err
	}
	list, err := s.AllFiles(ctx)
	if err != nil {
		return nil, err
	}
	return list, nil
}

// seal encrypts src into dst and, when the private key is here, reads it back to prove that it can be restored.
func (m *Manager) seal(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	sum := sha256.New()
	pr, pw := io.Pipe()
	go func() {
		w, err := age.Encrypt(pw, m.recipient)
		if err == nil {
			if _, err = io.Copy(io.MultiWriter(w, sum), in); err == nil {
				err = w.Close()
			}
		}
		pw.CloseWithError(err)
	}()
	defer pr.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	if err := writeAtomic(dst, pr); err != nil {
		return err
	}
	if m.identity == nil {
		return nil
	}
	if err := verify(dst, m.identity, sum); err != nil {
		os.Remove(dst)
		return fmt.Errorf("verification: %w", err)
	}
	return nil
}

func verify(path string, id age.Identity, want hash.Hash) error {
	got := sha256.New()
	if err := open(path, id, got); err != nil {
		return err
	}
	if string(got.Sum(nil)) != string(want.Sum(nil)) {
		return errors.New("content differs")
	}
	return nil
}

func open(path string, id age.Identity, w io.Writer) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r, err := age.Decrypt(bufio.NewReader(f), id)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r)
	return err
}

func writeAtomic(dst string, r io.Reader) error {
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".part-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		return err
	}
	if err := errors.Join(tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return err
	}
	if d, err := os.Open(filepath.Dir(dst)); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

// snapshots returns the snapshot names in dir, newest first.
func snapshots(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".db.age")
		if _, err := time.Parse(stamp, name); ok && err == nil {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	slices.Reverse(names)
	return names, nil
}

// retained picks the newest snapshot of each of the last days, weeks and months. Names come newest first.
func retained(names []string) map[string]bool {
	keep := map[string]bool{}
	for _, rule := range []struct {
		n   int
		key func(time.Time) string
	}{
		{keepDays, func(t time.Time) string { return t.Format("20060102") }},
		{keepWeeks, func(t time.Time) string { y, w := t.ISOWeek(); return fmt.Sprint(y, "-", w) }},
		{keepMonths, func(t time.Time) string { return t.Format("200601") }},
	} {
		seen := map[string]bool{}
		for _, name := range names {
			t, _ := time.Parse(stamp, name)
			if k := rule.key(t); !seen[k] && len(seen) < rule.n {
				seen[k], keep[name] = true, true
			}
		}
	}
	return keep
}

func (m *Manager) prune(snaps, fileDir string) error {
	names, err := snapshots(snaps)
	if err != nil {
		return err
	}
	keep, needed := retained(names), map[string]bool{}
	for _, n := range names {
		if !keep[n] {
			os.Remove(filepath.Join(snaps, n+".db.age"))
			os.Remove(filepath.Join(snaps, n+".list"))
			continue
		}
		b, err := os.ReadFile(filepath.Join(snaps, n+".list"))
		if err != nil {
			return fmt.Errorf("prune: %w", err) // without its list nothing may be deleted
		}
		for _, l := range strings.Fields(string(b)) {
			needed[l] = true
		}
	}
	return filepath.WalkDir(fileDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(fileDir, p)
		if !needed[strings.TrimSuffix(filepath.ToSlash(rel), ".age")] {
			return os.Remove(p)
		}
		return nil
	})
}

// Loop runs a backup each day at the given time, and soon after the start when the last one is over a day old.
func (m *Manager) Loop(ctx context.Context, at time.Duration) {
	last, _ := m.st.Meta(ctx, "backup_ok")
	ms, _ := strconv.ParseInt(last, 10, 64)
	wait := untilNext(m.now(), at)
	if m.now().Sub(time.UnixMilli(ms)) > 24*time.Hour {
		wait = min(wait, time.Minute)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if has, err := m.st.HasUsers(ctx); err == nil && has {
			m.Run(ctx)
		}
		wait = untilNext(m.now(), at)
	}
}

func untilNext(now time.Time, at time.Duration) time.Duration {
	h, min := int(at/time.Hour), int(at%time.Hour/time.Minute)
	next := time.Date(now.Year(), now.Month(), now.Day(), h, min, 0, 0, now.Location())
	if !next.After(now) {
		next = time.Date(now.Year(), now.Month(), now.Day()+1, h, min, 0, 0, now.Location())
	}
	return next.Sub(now)
}

// Lock takes an exclusive lock that ends with the process.
func Lock(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.ENOLCK) || errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.ENOSYS) {
		err = nil // some network disks cannot lock
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

type Restored struct {
	Snapshot string
	Files    int
	Missing  []string
}

// Restore builds dbPath and filesDir, which must not exist yet, from a snapshot. An empty name means the newest.
// The database moves into place last, so an interrupted restore never looks finished.
func Restore(ctx context.Context, from, key, name, dbPath, filesDir, keyPath string) (*Restored, error) {
	id, err := ParseKey(key)
	if err != nil {
		return nil, err
	}
	for _, p := range []string{dbPath, filesDir} {
		if entries, err := os.ReadDir(p); err == nil && len(entries) == 0 {
			continue
		}
		if _, err := os.Lstat(p); err == nil {
			return nil, fmt.Errorf("%s already exists", p)
		}
	}
	root := filepath.Join(from, fingerprint(id.Recipient()))
	names, err := snapshots(filepath.Join(root, "snapshots"))
	if err != nil || len(names) == 0 {
		return nil, errors.New("no backup made with this key was found")
	}
	if name == "" {
		name = names[0]
	} else if !slices.Contains(names, name) {
		return nil, fmt.Errorf("no snapshot %q, available: %s", name, strings.Join(names, ", "))
	}

	work, err := os.MkdirTemp(filepath.Dir(dbPath), "restore-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	db := filepath.Join(work, "notes.db")
	if err := extract(filepath.Join(root, "snapshots", name+".db.age"), id, db); err != nil {
		return nil, fmt.Errorf("snapshot: %w", err)
	}
	st, err := store.Open(ctx, db)
	if err != nil {
		return nil, err
	}
	defer st.Close()
	if err := st.Check(ctx); err != nil {
		return nil, err
	}
	list, err := st.AllFiles(ctx)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(st.EndAllSessions(ctx), st.NewEpoch(ctx)); err != nil {
		return nil, err
	}

	res := &Restored{Snapshot: name}
	blobs := filepath.Join(work, "files")
	files, err := media.NewFiles(blobs, filepath.Join(work, "tmp"))
	if err != nil {
		return nil, err
	}
	for _, f := range list {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !auth.ValidID(f.UserID) || !auth.ValidID(f.ID) {
			return nil, errors.New("the snapshot is damaged")
		}
		dst := files.Path(f.UserID, f.ID)
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return nil, err
		}
		if err := extract(filepath.Join(root, "files", f.UserID, f.ID+".age"), id, dst); err != nil {
			slog.Error("attachment cannot be restored", "name", f.Name, "error", err)
			res.Missing = append(res.Missing, f.Name)
			continue
		}
		if f.Thumb {
			files.Rethumb(f.UserID, f.ID)
		}
		res.Files++
	}
	if err := st.Close(); err != nil { // also folds the write-ahead log into the file
		return nil, err
	}
	if err := os.WriteFile(keyPath, []byte(id.String()+"\n"), 0o600); err != nil {
		return nil, err
	}
	os.Remove(filesDir) // empty, checked above
	if err := os.Rename(blobs, filesDir); err != nil {
		return nil, err
	}
	return res, os.Rename(db, dbPath)
}

func extract(src string, id age.Identity, dst string) error {
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := errors.Join(open(src, id, f), f.Sync(), f.Close()); err != nil {
		os.Remove(dst)
		return err
	}
	return nil
}
