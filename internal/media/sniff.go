// Package media keeps attachments on disk, finds out what they are and makes thumbnails.
package media

import (
	"bytes"
	"net/http"
	"path"
	"strings"
)

const (
	KindImage = "image"
	KindAudio = "audio"
	KindVideo = "video"
	KindFile  = "file"

	octet = "application/octet-stream"
)

// inline lists the only types that are ever shown inside the page. Everything else is a download.
var inline = map[string]string{
	"image/png": KindImage, "image/jpeg": KindImage, "image/gif": KindImage, "image/webp": KindImage, "image/avif": KindImage,
	"audio/mpeg": KindAudio, "audio/wav": KindAudio, "audio/ogg": KindAudio, "audio/webm": KindAudio, "audio/mp4": KindAudio,
	"audio/flac": KindAudio, "audio/3gpp": KindAudio, "audio/aac": KindAudio,
	"video/mp4": KindVideo, "video/webm": KindVideo,
}

func Inline(mime string) bool { return inline[mime] != "" }

// Sniff decides the type from the content. The declared type only settles whether a container holds sound or video.
func Sniff(head []byte, declared, name string) (mime, kind string) {
	mime = sniff(head, strings.HasPrefix(declared, "audio/"), strings.ToLower(path.Ext(name)))
	if k := inline[mime]; k != "" {
		return mime, k
	}
	return mime, KindFile
}

func sniff(head []byte, audio bool, ext string) string {
	audio = audio || ext == ".m4a" || ext == ".weba"
	av := func(sound, video string) string {
		if audio {
			return sound
		}
		return video
	}
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		switch brand := string(head[8:12]); {
		case brand == "avif" || brand == "avis":
			return "image/avif"
		case strings.HasPrefix(brand, "hei") || brand == "mif1" || brand == "msf1":
			return octet
		case strings.HasPrefix(brand, "M4A"):
			return "audio/mp4"
		case strings.HasPrefix(brand, "3g"):
			return av("audio/3gpp", octet)
		case strings.HasPrefix(brand, "qt"):
			return octet
		default:
			return av("audio/mp4", "video/mp4")
		}
	}
	if bytes.HasPrefix(head, []byte("fLaC")) {
		return "audio/flac"
	}
	if len(head) > 2 && head[0] == 0xff && (ext == ".mp3" || ext == ".aac") {
		if head[1]&0xf6 == 0xf0 {
			return "audio/aac"
		}
		if head[1]&0xe0 == 0xe0 {
			return "audio/mpeg"
		}
	}
	switch m := http.DetectContentType(head); m {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "audio/mpeg", "application/pdf":
		return m
	case "audio/wave":
		return "audio/wav"
	case "application/ogg":
		return "audio/ogg"
	case "video/webm":
		return av("audio/webm", "video/webm")
	}
	return octet
}
