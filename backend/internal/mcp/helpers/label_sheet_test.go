package helpers

import (
	"bytes"
	"compress/zlib"
	"io"
	"testing"
	"unicode/utf16"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
)

func pdfStreams(pdf []byte) []byte {
	var out bytes.Buffer
	for _, part := range bytes.Split(pdf, []byte("endstream")) {
		_, data, ok := bytes.Cut(part, []byte("stream\n"))
		if !ok {
			continue
		}
		if r, err := zlib.NewReader(bytes.NewReader(data)); err == nil {
			_, _ = io.Copy(&out, r)
		}
	}
	return out.Bytes()
}

func utf16BE(s string) []byte {
	var out []byte
	for _, u := range utf16.Encode([]rune(s)) {
		out = append(out, byte(u>>8), byte(u))
	}
	return out
}

func TestLabelSheetPrintsCaptions(t *testing.T) {
	pdf, err := GenerateLabelSheetPDF([]LabelEntry{
		{URL: "https://hb.example/item/1", Caption: "Böhrer Ключ", Kind: "item"},
		{URL: "https://hb.example/item/2", Caption: "工具 🛠 " + string(bytes.Repeat([]byte("long "), 80)), Kind: "item"},
	}, 5, "Homebox")
	require.NoError(t, err)
	assert.Contains(t, string(pdfStreams(pdf)), string(utf16BE("Böhrer Ключ")))
}

func TestPrintableTextReplacesMissingGlyphs(t *testing.T) {
	font, err := sfnt.Parse(goregular.TTF)
	require.NoError(t, err)
	assert.Equal(t, "Böhrer ?? ? x", printableText(font, "Böhrer 工具 🛠\nx"))
}
