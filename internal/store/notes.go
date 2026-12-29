package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

type Item struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Checked bool   `json:"checked"`
	Indent  int    `json:"indent"`
}

type Note struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	Kind      string   `json:"kind"`
	Items     []Item   `json:"items"`
	Color     string   `json:"color"`
	Labels    []string `json:"labels"`
	Pinned    bool     `json:"pinned"`
	Archived  bool     `json:"archived"`
	TrashedAt int64    `json:"trashedAt"`
	Position  float64  `json:"position"`
	CreatedAt int64    `json:"createdAt"`
	UpdatedAt int64    `json:"updatedAt"`
	Rev       int64    `json:"rev"`
	Seq       int64    `json:"seq"`
	Deleted   bool     `json:"deleted,omitempty"`
	Files     []File   `json:"files"`
}

type File struct {
	UserID    string `json:"-"`
	ID        string `json:"id"`
	NoteID    string `json:"noteId"`
	Name      string `json:"name"`
	Mime      string `json:"mime"`
	Kind      string `json:"kind"`
	Size      int64  `json:"size"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Thumb     bool   `json:"thumb"`
	CreatedAt int64  `json:"createdAt"`
}

type Label struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Seq     int64  `json:"seq"`
	Deleted bool   `json:"deleted,omitempty"`
}

var Colors = []string{"default", "red", "orange", "yellow", "green", "teal", "blue", "purple", "pink", "brown", "gray"}

const (
	maxTitle  = 1_000
	maxBody   = 200_000
	maxItems  = 2_000
	maxLabels = 200
	maxName   = 100
	maxTime   = 1 << 45 // the year 3084, in milliseconds
)

// What one account may store besides attachments. Nobody gets near this by writing.
// Without a limit one account could fill the disk for all.
var (
	maxText   int64 = 128 << 20 // bytes in all notes together
	maxRows   int64 = 200_000   // notes, including the traces of deleted ones
	maxTags   int64 = 10_000    // labels, likewise
	maxStored int64 = 50_000    // attachments
)

var ErrInvalid = errors.New("invalid note")

// checkText refuses to go on once the account holds too much text.
func checkText(tx *sql.Tx, userID string) error {
	var rows, size int64
	if err := tx.QueryRow(`SELECT count(*), COALESCE(SUM(octet_length(title) + octet_length(body) + octet_length(items)), 0)
		FROM notes WHERE user_id = ?`, userID).Scan(&rows, &size); err != nil {
		return err
	}
	if rows > maxRows || size > maxText {
		return ErrQuota
	}
	return nil
}

// Normalize checks the limits and fills empty lists.
func (n *Note) Normalize(validID func(string) bool) error {
	if n.Items == nil {
		n.Items = []Item{}
	}
	if n.Labels == nil {
		n.Labels = []string{}
	}
	ok := validID(n.ID) && (n.Kind == "text" || n.Kind == "list") && slices.Contains(Colors, n.Color) &&
		utf8.RuneCountInString(n.Title) <= maxTitle && utf8.RuneCountInString(n.Body) <= maxBody &&
		len(n.Items) <= maxItems && len(n.Labels) <= maxLabels &&
		n.Position > -maxTime && n.Position < maxTime &&
		inTime(n.CreatedAt) && inTime(n.UpdatedAt) && inTime(n.TrashedAt)
	total := 0
	for _, it := range n.Items {
		total += len(it.Text)
		ok = ok && validID(it.ID) && (it.Indent == 0 || it.Indent == 1)
	}
	for _, l := range n.Labels {
		ok = ok && validID(l)
	}
	if !ok || total > 4*maxBody {
		return ErrInvalid
	}
	return nil
}

func inTime(ms int64) bool { return ms >= 0 && ms < maxTime }

// CleanLabel trims a label name and reports whether it can be used.
func CleanLabel(name string) (string, bool) {
	name = strings.Join(strings.Fields(name), " ")
	return name, name != "" && utf8.RuneCountInString(name) <= maxName
}

func nextSeq(tx *sql.Tx, userID string) (int64, error) {
	var seq int64
	err := tx.QueryRow("UPDATE users SET seq = seq + 1 WHERE id = ? RETURNING seq", userID).Scan(&seq)
	return seq, notFound(err)
}

const noteCols = `id, title, body, kind, items, color, labels, pinned, archived, trashed_at, position, created_at, updated_at, rev, seq, deleted`

func scanNote(row interface{ Scan(...any) error }) (*Note, error) {
	n := Note{Files: []File{}}
	var items, labels string
	if err := row.Scan(&n.ID, &n.Title, &n.Body, &n.Kind, &items, &n.Color, &labels, &n.Pinned, &n.Archived, &n.TrashedAt,
		&n.Position, &n.CreatedAt, &n.UpdatedAt, &n.Rev, &n.Seq, &n.Deleted); err != nil {
		return nil, notFound(err)
	}
	if err := json.Unmarshal([]byte(items), &n.Items); err != nil {
		return nil, err
	}
	return &n, json.Unmarshal([]byte(labels), &n.Labels)
}

type querier interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

func getNote(q querier, userID, id string) (*Note, error) {
	n, err := scanNote(q.QueryRow("SELECT "+noteCols+" FROM notes WHERE user_id = ? AND id = ?", userID, id))
	if err != nil {
		return nil, err
	}
	return n, addFiles(q, userID, []*Note{n})
}

const fileCols = "user_id, id, note_id, name, mime, kind, size, width, height, thumb, created_at"

func scanFile(row interface{ Scan(...any) error }) (*File, error) {
	var f File
	err := row.Scan(&f.UserID, &f.ID, &f.NoteID, &f.Name, &f.Mime, &f.Kind, &f.Size, &f.Width, &f.Height, &f.Thumb, &f.CreatedAt)
	return &f, notFound(err)
}

func addFiles(q querier, userID string, notes []*Note) error {
	if len(notes) == 0 {
		return nil
	}
	byID := make(map[string]*Note, len(notes))
	ids := make([]string, len(notes))
	for i, n := range notes {
		byID[n.ID], ids[i] = n, n.ID
	}
	list, _ := json.Marshal(ids)
	rows, err := q.Query("SELECT "+fileCols+" FROM files WHERE user_id = ? AND note_id IN (SELECT value FROM json_each(?)) ORDER BY created_at, id", userID, string(list))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return err
		}
		byID[f.NoteID].Files = append(byID[f.NoteID].Files, *f)
	}
	return rows.Err()
}

func writeNote(tx *sql.Tx, userID string, n *Note) error {
	items, _ := json.Marshal(n.Items)
	labels, _ := json.Marshal(n.Labels)
	_, err := tx.Exec(`INSERT INTO notes (user_id, `+noteCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(user_id, id) DO UPDATE SET title=excluded.title, body=excluded.body, kind=excluded.kind, items=excluded.items,
		color=excluded.color, labels=excluded.labels, pinned=excluded.pinned, archived=excluded.archived, trashed_at=excluded.trashed_at,
		position=excluded.position, created_at=excluded.created_at, updated_at=excluded.updated_at, rev=excluded.rev, seq=excluded.seq, deleted=excluded.deleted`,
		userID, n.ID, n.Title, n.Body, n.Kind, string(items), n.Color, string(labels), n.Pinned, n.Archived, n.TrashedAt,
		n.Position, n.CreatedAt, n.UpdatedAt, n.Rev, n.Seq, n.Deleted)
	return err
}

func sameContent(a, b *Note) bool {
	return a.Title == b.Title && a.Body == b.Body && a.Kind == b.Kind && slices.Equal(a.Items, b.Items) && a.Color == b.Color &&
		slices.Equal(a.Labels, b.Labels) && a.Pinned == b.Pinned && a.Archived == b.Archived && a.TrashedAt == b.TrashedAt &&
		a.Position == b.Position && a.Deleted == b.Deleted
}

// PutNote stores n when base is the revision the server holds (0 for a new note).
// Otherwise it returns the stored note together with ErrConflict.
func (s *Store) PutNote(ctx context.Context, userID string, base int64, n *Note) (*Note, error) {
	var out *Note
	err := s.tx(ctx, func(tx *sql.Tx) error {
		cur, err := getNote(tx, userID, n.ID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		n.Deleted, n.Files, n.Rev = false, []File{}, 1
		if cur != nil {
			if sameContent(cur, n) { // a retry after a lost answer
				out = cur
				return nil
			}
			if cur.Rev != base || cur.Deleted {
				out = cur
				return ErrConflict
			}
			n.Rev, n.Files, n.CreatedAt = cur.Rev+1, cur.Files, cur.CreatedAt
		}
		if n.Seq, err = nextSeq(tx, userID); err != nil {
			return err
		}
		if err := writeNote(tx, userID, n); err != nil {
			return err
		}
		out = n
		if cur != nil && n.size() <= cur.size() { // making a note shorter always works
			return nil
		}
		return checkText(tx, userID)
	})
	return out, err
}

func (n *Note) size() int {
	size := len(n.Title) + len(n.Body)
	for _, i := range n.Items {
		size += len(i.ID) + len(i.Text) + 50
	}
	return size
}

// DeleteNote leaves a tombstone, so that other devices learn about it, and returns the files to remove from disk.
func (s *Store) DeleteNote(ctx context.Context, userID, id string, base int64) (files []File, cur *Note, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if cur, err = getNote(tx, userID, id); err != nil {
			return err
		}
		if cur.Deleted {
			return nil
		}
		if cur.Rev != base {
			return ErrConflict
		}
		files = cur.Files
		cur, err = entomb(tx, userID, cur)
		return err
	})
	return files, cur, err
}

func entomb(tx *sql.Tx, userID string, n *Note) (*Note, error) {
	if _, err := tx.Exec("DELETE FROM files WHERE user_id = ? AND note_id = ?", userID, n.ID); err != nil {
		return nil, err
	}
	seq, err := nextSeq(tx, userID)
	if err != nil {
		return nil, err
	}
	t := &Note{ID: n.ID, Kind: "text", Color: "default", Items: []Item{}, Labels: []string{}, Files: []File{},
		CreatedAt: n.CreatedAt, UpdatedAt: nowMS(), Rev: n.Rev + 1, Seq: seq, Deleted: true}
	return t, writeNote(tx, userID, t)
}

// PurgeTrash deletes notes that went to the trash before the given time.
func (s *Store) PurgeTrash(ctx context.Context, before int64) (files []File, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.Query("SELECT user_id, id FROM notes WHERE deleted = 0 AND trashed_at > 0 AND trashed_at < ?", before)
		if err != nil {
			return err
		}
		var refs [][2]string
		for rows.Next() {
			var r [2]string
			if err := rows.Scan(&r[0], &r[1]); err != nil {
				rows.Close()
				return err
			}
			refs = append(refs, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, r := range refs {
			n, err := getNote(tx, r[0], r[1])
			if err != nil {
				return err
			}
			files = append(files, n.Files...)
			if _, err := entomb(tx, r[0], n); err != nil {
				return err
			}
		}
		return nil
	})
	return files, err
}

func (s *Store) Note(ctx context.Context, userID, id string) (*Note, error) {
	var n *Note
	err := s.tx(ctx, func(tx *sql.Tx) (err error) { n, err = getNote(tx, userID, id); return err })
	return n, err
}

type Changes struct {
	Epoch  string  `json:"epoch"`
	Seq    int64   `json:"seq"`
	More   bool    `json:"more"`
	Notes  []*Note `json:"notes"`
	Labels []Label `json:"labels"`
}

// maxAnswer bounds the text in one answer, so that a few huge notes cannot exhaust the memory.
const maxAnswer = 4 << 20

// Changes returns what happened after since, at most limit notes and about maxAnswer bytes of text at a time.
func (s *Store) Changes(ctx context.Context, userID string, since int64, limit int) (*Changes, error) {
	c := &Changes{Notes: []*Note{}, Labels: []Label{}}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := tx.QueryRow("SELECT (SELECT value FROM meta WHERE key = 'epoch'), seq FROM users WHERE id = ?", userID).Scan(&c.Epoch, &c.Seq); err != nil {
		return nil, notFound(err)
	}
	rows, err := tx.Query("SELECT "+noteCols+" FROM notes WHERE user_id = ? AND seq > ? ORDER BY seq LIMIT ?", userID, since, limit+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	size := 0
	for rows.Next() {
		if len(c.Notes) == limit || size > maxAnswer {
			c.More, c.Seq = true, c.Notes[len(c.Notes)-1].Seq
			break
		}
		n, err := scanNote(rows)
		if err != nil {
			return nil, err
		}
		size += n.size()
		c.Notes = append(c.Notes, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if err := addFiles(tx, userID, c.Notes); err != nil {
		return nil, err
	}
	lrows, err := tx.Query("SELECT id, name, seq, deleted FROM labels WHERE user_id = ? AND seq > ? ORDER BY seq", userID, since)
	if err != nil {
		return nil, err
	}
	defer lrows.Close()
	for lrows.Next() {
		var l Label
		if err := lrows.Scan(&l.ID, &l.Name, &l.Seq, &l.Deleted); err != nil {
			return nil, err
		}
		c.Labels = append(c.Labels, l)
	}
	return c, lrows.Err()
}

func (s *Store) PutLabel(ctx context.Context, userID string, l *Label) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return putLabel(tx, userID, l) })
}

func putLabel(tx *sql.Tx, userID string, l *Label) (err error) {
	if l.Seq, err = nextSeq(tx, userID); err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO labels VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(user_id, id) DO UPDATE SET name = excluded.name, seq = excluded.seq, deleted = excluded.deleted`,
		userID, l.ID, l.Name, l.Seq, l.Deleted)
	if err != nil {
		return err
	}
	var rows int64
	if err := tx.QueryRow("SELECT count(*) FROM labels WHERE user_id = ?", userID).Scan(&rows); err != nil {
		return err
	}
	if rows > maxTags {
		return ErrQuota
	}
	return nil
}

func (s *Store) Labels(ctx context.Context, userID string) ([]Label, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name, seq FROM labels WHERE user_id = ? AND deleted = 0 ORDER BY name", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Label
	for rows.Next() {
		var l Label
		if err := rows.Scan(&l.ID, &l.Name, &l.Seq); err != nil {
			return nil, err
		}
		list = append(list, l)
	}
	return list, rows.Err()
}

// Import adds labels and notes in one transaction. A note that is still there is skipped. One that was
// deleted for good comes back under the id that next derives, so importing twice never makes duplicates.
// It returns the id each added note got.
func (s *Store) Import(ctx context.Context, userID string, labels []Label, notes []*Note, next func(string) string) (map[string]string, error) {
	added := map[string]string{}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		for i := range labels {
			if err := putLabel(tx, userID, &labels[i]); err != nil {
				return err
			}
		}
		for _, n := range notes {
			given, live := n.ID, false
			for {
				var deleted bool
				err := tx.QueryRow("SELECT deleted FROM notes WHERE user_id = ? AND id = ?", userID, n.ID).Scan(&deleted)
				if errors.Is(err, sql.ErrNoRows) {
					break
				}
				if err != nil {
					return err
				}
				if !deleted {
					live = true
					break
				}
				n.ID = next(n.ID)
			}
			if live {
				continue
			}
			var err error
			if n.Seq, err = nextSeq(tx, userID); err != nil {
				return err
			}
			n.Rev, n.Deleted = 1, false
			if err := writeNote(tx, userID, n); err != nil {
				return err
			}
			added[given] = n.ID
		}
		return checkText(tx, userID)
	})
	return added, err
}

// AddFile attaches a stored file to a note. It moves the note's seq but not its rev: attachments never conflict with text.
func (s *Store) AddFile(ctx context.Context, f *File, quota int64) (*Note, error) {
	var out *Note
	err := s.tx(ctx, func(tx *sql.Tx) error {
		n, err := getNote(tx, f.UserID, f.NoteID)
		if err != nil {
			return err
		}
		if n.Deleted {
			return ErrNotFound
		}
		var exists bool
		var count, used int64
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM files WHERE user_id = ? AND id = ?), count(*), COALESCE(SUM(size), 0) FROM files WHERE user_id = ?",
			f.UserID, f.ID, f.UserID).Scan(&exists, &count, &used); err != nil {
			return err
		}
		if exists {
			return ErrExists
		}
		if used+f.Size > quota || count >= maxStored {
			return ErrQuota
		}
		f.CreatedAt = nowMS()
		if _, err := tx.Exec("INSERT INTO files ("+fileCols+") VALUES (?,?,?,?,?,?,?,?,?,?,?)",
			f.UserID, f.ID, f.NoteID, f.Name, f.Mime, f.Kind, f.Size, f.Width, f.Height, f.Thumb, f.CreatedAt); err != nil {
			return err
		}
		out, err = touch(tx, f.UserID, f.NoteID)
		return err
	})
	return out, err
}

func touch(tx *sql.Tx, userID, noteID string) (*Note, error) {
	seq, err := nextSeq(tx, userID)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec("UPDATE notes SET seq = ? WHERE user_id = ? AND id = ?", seq, userID, noteID); err != nil {
		return nil, err
	}
	return getNote(tx, userID, noteID)
}

func (s *Store) File(ctx context.Context, userID, id string) (*File, error) {
	return scanFile(s.db.QueryRowContext(ctx, "SELECT "+fileCols+" FROM files WHERE user_id = ? AND id = ?", userID, id))
}

func (s *Store) DeleteFile(ctx context.Context, userID, id string) (*Note, error) {
	var out *Note
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var noteID string
		if err := tx.QueryRow("DELETE FROM files WHERE user_id = ? AND id = ? RETURNING note_id", userID, id).Scan(&noteID); err != nil {
			return notFound(err)
		}
		var err error
		out, err = touch(tx, userID, noteID)
		return err
	})
	return out, err
}

// EachNote calls f for every note that is not deleted for good. It holds only a few megabytes at a time.
func (s *Store) EachNote(ctx context.Context, userID string, f func(*Note) error) error {
	seen := map[string]bool{} // a note changed in the meantime would come twice
	for since := int64(0); ; {
		c, err := s.Changes(ctx, userID, since, 500)
		if err != nil {
			return err
		}
		for _, n := range c.Notes {
			if n.Deleted || seen[n.ID] {
				continue
			}
			seen[n.ID] = true
			if err := f(n); err != nil {
				return err
			}
		}
		if since = c.Seq; !c.More {
			return nil
		}
	}
}

// AllFiles lists every attachment, for backups and for finding orphans on disk.
func (s *Store) AllFiles(ctx context.Context) ([]File, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+fileCols+" FROM files ORDER BY user_id, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []File
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *f)
	}
	return list, rows.Err()
}
