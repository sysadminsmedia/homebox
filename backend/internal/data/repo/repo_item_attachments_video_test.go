package repo

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDetectContentType(t *testing.T) {
	ftyp := func(brand string) []byte {
		return append([]byte("\x00\x00\x00\x14ftyp"+brand), "\x00\x00\x00\x00"+brand...)
	}

	tests := []struct {
		name string
		data []byte
		want string
	}{
		{"quicktime", ftyp("qt  "), "video/quicktime"},
		{"3gpp", ftyp("3gp4"), "video/3gpp"},
		{"3gpp2", ftyp("3g2a"), "video/3gpp2"},
		{"isom", ftyp("isom"), "video/mp4"},
		{"mp4", ftyp("mp42"), "video/mp4"},
		{"webm", []byte("\x1A\x45\xDF\xA3rest"), "video/webm"},
		{"heic is left alone", ftyp("heic"), "application/octet-stream"},
		{"avif is left alone", ftyp("avif"), "application/octet-stream"},
		{"short", []byte("\x00\x00\x00\x14ftyp"), "application/octet-stream"},
		{"pdf", []byte("%PDF-1.7"), "application/pdf"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, detectContentType(tt.data))
		})
	}
}
