// Package transfer moves notes in from Google Keep and in and out of this application's own ZIP format.
package transfer

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"

	"notes/internal/media"
	"notes/internal/store"
)

const (
	appName    = "notes"
	indexName  = "notes.json"
	appVersion = 1
)

// index is the start of notes.json. The array "notes" follows.
type index struct {
	App        string        `json:"app"`
	Version    int           `json:"version"`
	ExportedAt time.Time     `json:"exportedAt"`
	Labels     []store.Label `json:"labels"`
}

func filePath(f *store.File) string { return "files/" + f.ID + "/" + f.Name }

// Export writes notes.json for a later import, one Markdown file for each note and all attachments.
func Export(ctx context.Context, st *store.Store, files *media.Files, userID string, w io.Writer) error {
	labels, err := st.Labels(ctx, userID)
	if err != nil {
		return err
	}
	names := map[string]string{}
	for _, l := range labels {
		names[l.ID] = l.Name
	}
	z := zip.NewWriter(w)
	now := time.Now()
	create := func(name string, method uint16, at time.Time) (io.Writer, error) {
		return z.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: at})
	}

	out, err := create(indexName, zip.Deflate, now)
	if err != nil {
		return err
	}
	// Note by note, so that the export of a large account does not need a large memory.
	head, err := json.Marshal(index{appName, appVersion, now.UTC(), labels})
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "%s,\"notes\":[", head[:len(head)-1]); err != nil {
		return err
	}
	sep := "\n"
	if err := st.EachNote(ctx, userID, func(n *store.Note) error {
		b, err := json.Marshal(n)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "%s%s", sep, b)
		sep = ",\n"
		return err
	}); err != nil {
		return err
	}
	if _, err := io.WriteString(out, "\n]}\n"); err != nil {
		return err
	}
	if err := st.EachNote(ctx, userID, func(n *store.Note) error {
		at := time.UnixMilli(n.UpdatedAt)
		out, err := create(markdownName(n), zip.Deflate, at)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(out, markdown(n, names)); err != nil {
			return err
		}
		for i := range n.Files {
			if err := exportFile(files, userID, &n.Files[i], create); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return z.Close()
}

func exportFile(files *media.Files, userID string, f *store.File, create func(string, uint16, time.Time) (io.Writer, error)) error {
	in, err := os.Open(files.Path(userID, f.ID))
	if errors.Is(err, fs.ErrNotExist) { // deleted while the export was running
		return nil
	}
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := create(filePath(f), zip.Store, time.UnixMilli(f.CreatedAt))
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return err
}

func markdownName(n *store.Note) string {
	dir := "notes"
	switch {
	case n.TrashedAt > 0:
		dir = "trash"
	case n.Archived:
		dir = "archive"
	}
	title := n.Title
	if strings.TrimSpace(title) == "" {
		title, _, _ = strings.Cut(strings.TrimSpace(n.Body), "\n")
	}
	if strings.TrimSpace(title) == "" {
		title = time.UnixMilli(n.CreatedAt).UTC().Format("2006-01-02")
	}
	if r := []rune(title); len(r) > 60 {
		title = string(r[:60])
	}
	return fmt.Sprintf("%s/%s (%s).md", dir, media.CleanName(strings.ReplaceAll(title, "/", "-")), n.ID[:8])
}

func markdown(n *store.Note, labels map[string]string) string {
	var b strings.Builder
	b.WriteString("---\n")
	field := func(k string, v any) {
		j, _ := json.Marshal(v) // a JSON value is also valid YAML
		fmt.Fprintf(&b, "%s: %s\n", k, j)
	}
	if n.Title != "" {
		field("title", n.Title)
	}
	field("created", time.UnixMilli(n.CreatedAt).UTC().Format(time.RFC3339))
	field("updated", time.UnixMilli(n.UpdatedAt).UTC().Format(time.RFC3339))
	names := []string{}
	for _, l := range n.Labels {
		if labels[l] != "" {
			names = append(names, labels[l])
		}
	}
	if len(names) > 0 {
		field("tags", names)
	}
	if n.Color != "default" {
		field("color", n.Color)
	}
	if n.Pinned {
		field("pinned", true)
	}
	b.WriteString("---\n\n")
	if n.Title != "" {
		b.WriteString("# " + n.Title + "\n\n")
	}
	if n.Body != "" {
		b.WriteString(n.Body + "\n\n")
	}
	if n.Kind == "list" {
		for _, it := range n.Items {
			mark := " "
			if it.Checked {
				mark = "x"
			}
			fmt.Fprintf(&b, "%s- [%s] %s\n", strings.Repeat("  ", it.Indent), mark, strings.ReplaceAll(it.Text, "\n", " "))
		}
		b.WriteString("\n")
	}
	for i := range n.Files {
		f := &n.Files[i]
		bang := ""
		if f.Kind == media.KindImage {
			bang = "!"
		}
		fmt.Fprintf(&b, "%s[%s](<../%s>)\n", bang, strings.NewReplacer("[", "(", "]", ")").Replace(f.Name), filePath(f))
	}
	return b.String()
}
