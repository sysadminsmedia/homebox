package repo

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDetectContentType(t *testing.T) {
	cases := []struct {
		name string
		head string
		want string
	}{
		{"plain svg", `<svg xmlns="http://www.w3.org/2000/svg"></svg>`, MimeTypeSVG},
		{"xml declaration", `<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<svg width="1"/>`, MimeTypeSVG},
		{"comment and doctype", "<!-- a -->\n<!DOCTYPE svg PUBLIC \"x\">\n<svg>", MimeTypeSVG},
		{"byte order mark", "\xef\xbb\xbf<svg>", MimeTypeSVG},
		{"upper case", `<SVG xmlns="x">`, MimeTypeSVG},
		{"html stays html", `<!DOCTYPE html><html><svg></svg></html>`, "text/html; charset=utf-8"},
		{"other xml stays xml", `<?xml version="1.0"?><note></note>`, "text/xml; charset=utf-8"},
		{"svgx is not svg", `<svgx>`, "text/plain; charset=utf-8"},
		{"plain text", `hello`, "text/plain; charset=utf-8"},
		{"png is untouched", "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR", "image/png"},
		{"unterminated declaration", `<?xml version="1.0"`, "text/xml; charset=utf-8"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, detectContentType([]byte(c.head)))
		})
	}
}
