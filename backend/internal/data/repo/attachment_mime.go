package repo

import (
	"bytes"
	"net/http"
	"strings"
)

// MimeTypeSVG is what an uploaded SVG is stored as. http.DetectContentType
// reports SVG as text/plain or text/xml, so it is recognised here instead.
const MimeTypeSVG = "image/svg+xml"

// detectContentType sniffs head like http.DetectContentType, and recognises an
// SVG document by its root element. The file name is not trusted, so a renamed
// file is not promoted to an image.
func detectContentType(head []byte) string {
	contentType := http.DetectContentType(head)
	if strings.HasPrefix(contentType, "text/") && looksLikeSVG(head) {
		return MimeTypeSVG
	}
	return contentType
}

// looksLikeSVG skips the BOM, the XML declaration, comments and a doctype, and
// reports whether the first element is <svg.
func looksLikeSVG(head []byte) bool {
	b := bytes.TrimPrefix(head, []byte("\xef\xbb\xbf"))
	for {
		b = bytes.TrimLeft(b, " \t\r\n")
		switch {
		case bytes.HasPrefix(b, []byte("<?")):
			end := bytes.Index(b, []byte("?>"))
			if end < 0 {
				return false
			}
			b = b[end+2:]
		case bytes.HasPrefix(b, []byte("<!--")):
			end := bytes.Index(b, []byte("-->"))
			if end < 0 {
				return false
			}
			b = b[end+3:]
		case bytes.HasPrefix(b, []byte("<!")):
			end := bytes.IndexByte(b, '>')
			if end < 0 {
				return false
			}
			b = b[end+1:]
		default:
			return len(b) >= 5 && strings.EqualFold(string(b[:4]), "<svg") && strings.ContainsRune(" \t\r\n>/", rune(b[4]))
		}
	}
}
