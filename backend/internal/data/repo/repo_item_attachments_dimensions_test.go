package repo

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pngHeader builds a PNG signature plus a valid IHDR chunk declaring w x h. That is
// all image.DecodeConfig reads, so it stands in for a decompression bomb without
// generating one.
func pngHeader(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.WriteString("\x89PNG\r\n\x1a\n")

	data := make([]byte, 13)
	binary.BigEndian.PutUint32(data[0:4], w)
	binary.BigEndian.PutUint32(data[4:8], h)
	data[8] = 8 // bit depth
	data[9] = 0 // grayscale

	chunk := append([]byte("IHDR"), data...)
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(data)))
	buf.Write(chunk)
	_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(chunk))

	return buf.Bytes()
}

func TestCheckThumbnailSourceDimensions(t *testing.T) {
	const limit = 120_000_000

	t.Run("rejects oversized declared dimensions", func(t *testing.T) {
		err := checkThumbnailSourceDimensions("image/png", pngHeader(30000, 30000), limit)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exceed")
	})

	t.Run("accepts normal image", func(t *testing.T) {
		var buf bytes.Buffer
		require.NoError(t, png.Encode(&buf, image.NewGray(image.Rect(0, 0, 64, 48))))
		assert.NoError(t, checkThumbnailSourceDimensions("image/png", buf.Bytes(), limit))
	})

	t.Run("unsupported types pass through", func(t *testing.T) {
		assert.NoError(t, checkThumbnailSourceDimensions("application/pdf", []byte("%PDF"), limit))
	})

	t.Run("disabled when limit is zero", func(t *testing.T) {
		assert.NoError(t, checkThumbnailSourceDimensions("image/png", pngHeader(30000, 30000), 0))
	})
}
