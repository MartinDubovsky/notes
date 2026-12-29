package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"notes/internal/auth"
	"notes/internal/store"
)

func TestSniff(t *testing.T) {
	for _, c := range []struct{ head, declared, name, mime, kind string }{
		{"<html><script>alert(1)</script>", "image/png", "a.png", octet, KindFile},
		{"<svg xmlns='http://www.w3.org/2000/svg' onload='x'>", "image/svg+xml", "a.svg", octet, KindFile},
		{"%PDF-1.7", "application/pdf", "a.pdf", "application/pdf", KindFile},
		{"\x89PNG\r\n\x1a\n", "text/html", "a.html", "image/png", KindImage},
		{"\x1aE\xdf\xa3....webm", "audio/webm;codecs=opus", "r.webm", "audio/webm", KindAudio},
		{"\x1aE\xdf\xa3....webm", "video/webm", "r.webm", "video/webm", KindVideo},
		{"\x00\x00\x00\x18ftypisom", "audio/mp4", "r.m4a", "audio/mp4", KindAudio},
		{"\x00\x00\x00\x18ftyp3gp4", "audio/3gpp", "r.3gp", "audio/3gpp", KindAudio},
		{"\x00\x00\x00\x18ftypheic", "image/heic", "r.heic", octet, KindFile},
		{"", "image/png", "a.png", octet, KindFile},
	} {
		if m, k := Sniff([]byte(c.head), c.declared, c.name); m != c.mime || k != c.kind {
			t.Errorf("%s (%s): %s %s, want %s %s", c.name, c.declared, m, k, c.mime, c.kind)
		}
	}
}

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{
		"../../etc/passwd":       "passwd",
		`C:\Users\x\správa.docx`: "správa.docx",
		"..":                     "file",
		"":                       "file",
		"a\r\nSet-Cookie: x.txt": "aSet-Cookie x.txt",
		"faktura\u202efdp.exe":   "fakturafdp.exe",
	} {
		if got := CleanName(in); got != want {
			t.Errorf("CleanName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := CleanName(strings.Repeat("ž", 400) + ".pdf"); len([]rune(got)) != 150 || !strings.HasSuffix(got, ".pdf") {
		t.Errorf("long name: %q", got)
	}
}

func files(t *testing.T) *Files {
	d := t.TempDir()
	f, err := NewFiles(filepath.Join(d, "files"), filepath.Join(d, "tmp"))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func rec(name string) *store.File {
	return &store.File{UserID: auth.NewID(), ID: auth.NewID(), NoteID: auth.NewID(), Name: name}
}

func leftovers(t *testing.T, f *Files) (n int) {
	filepath.WalkDir(filepath.Dir(f.Dir), func(p string, d os.DirEntry, err error) error {
		if !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func TestSaveLimit(t *testing.T) {
	f := files(t)
	if err := f.Save(rec("a"), strings.NewReader("12345"), "", 5); err != nil {
		t.Fatal(err)
	}
	if err := f.Save(rec("b"), strings.NewReader("123456"), "", 5); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("%v", err)
	}
	if n := leftovers(t, f); n != 1 {
		t.Errorf("%d files on disk, want 1", n)
	}
}

func TestSaveRotatesThumbnail(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1000, 500)) // left half red, right half blue
	for y := range 500 {
		for x := range 1000 {
			c := color.RGBA{255, 0, 0, 255}
			if x >= 500 {
				c = color.RGBA{0, 0, 255, 255}
			}
			src.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	jpeg.Encode(&buf, src, nil)
	exif := []byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00")
	seg := append([]byte{0xff, 0xe1, 0, byte(len(exif) + 2)}, exif...)
	data := append(append([]byte{0xff, 0xd8}, seg...), buf.Bytes()[2:]...)

	f, r := files(t), rec("a.jpg")
	if err := f.Save(r, bytes.NewReader(data), "image/jpeg", 1<<20); err != nil {
		t.Fatal(err)
	}
	if r.Width != 500 || r.Height != 1000 || !r.Thumb {
		t.Fatalf("%+v", r)
	}
	b, _ := os.ReadFile(f.ThumbPath(r.UserID, r.ID))
	th, _, err := image.Decode(bytes.NewReader(b))
	if err != nil || th.Bounds().Dx() != 400 || th.Bounds().Dy() != 800 {
		t.Fatalf("thumbnail %v, %v", th.Bounds(), err)
	}
	if r, _, b, _ := th.At(200, 50).RGBA(); r < b { // rotated clockwise: the left side is now on top
		t.Error("wrong rotation")
	}
	if bytes.Contains(b, []byte("Exif")) {
		t.Error("the thumbnail carries EXIF data")
	}
}

func TestPixelBomb(t *testing.T) {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1, 1)))
	b := buf.Bytes()
	binary.BigEndian.PutUint32(b[16:], 60000)
	binary.BigEndian.PutUint32(b[20:], 60000)
	binary.BigEndian.PutUint32(b[29:], crc32.ChecksumIEEE(b[12:29]))
	f, r := files(t), rec("bomb.png")
	if err := f.Save(r, bytes.NewReader(b), "image/png", 1<<20); err != nil {
		t.Fatal(err)
	}
	if r.Thumb || r.Width != 60000 {
		t.Errorf("%+v", r)
	}
}

func FuzzOrientation(f *testing.F) {
	f.Add([]byte("\xff\xd8\xff\xe1\x00\x10Exif\x00\x00II*\x00\x08\x00\x00\x00"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if o := orientation(b); o < 1 || o > 8 {
			t.Fatal(o)
		}
	})
}
