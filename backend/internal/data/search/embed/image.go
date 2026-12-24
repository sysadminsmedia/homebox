package embed

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
)

const MaxImageBytes = 8 << 20
const maxImagePixels = 16 << 20

// ImageProvider is separate from the text provider: the local default never
// transmits photos externally and never compares incompatible vector spaces.
type ImageProvider interface {
	EmbedImage(context.Context, []byte) ([]float32, error)
}

// MultimodalImageProvider embeds text and images into the same learned space.
// Handcrafted providers deliberately do not implement this interface.
type MultimodalImageProvider interface {
	ImageProvider
	EmbedText(context.Context, string) ([]float32, error)
}

// JointImageProvider supports a single request carrying both sanitized item
// identity and an image or region into the configured shared projection.
type JointImageProvider interface {
	MultimodalImageProvider
	EmbedJoint(context.Context, string, []byte) ([]float32, error)
}

type LocalImageProvider struct{}

// EmbedImage produces a normalized, deterministic visual embedding using a
// color histogram, spatial cell averages and horizontal/vertical gradients.
// It is useful for similar photos/appearance, not learned object recognition.
func (LocalImageProvider) EmbedImage(ctx context.Context, data []byte) ([]float32, error) {
	if len(data) == 0 || len(data) > MaxImageBytes {
		return nil, fmt.Errorf("image must be between 1 and %d bytes", MaxImageBytes)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("unsupported image (JPEG, PNG or GIF required)")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width) > maxImagePixels/int64(cfg.Height) {
		return nil, fmt.Errorf("image dimensions exceed limit")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("invalid image")
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	b := img.Bounds()
	v := make([]float32, 64+4*4*3+2*4*4)
	var grid [32][32]float32
	for y := 0; y < 32; y++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		for x := 0; x < 32; x++ {
			px := b.Min.X + (2*x+1)*b.Dx()/64
			py := b.Min.Y + (2*y+1)*b.Dy()/64
			r, g, bl, a := img.At(px, py).RGBA()
			// Composite transparent pixels against white for stable PNG matching.
			r += 65535 - a
			g += 65535 - a
			bl += 65535 - a
			idx := int(r>>14)*16 + int(g>>14)*4 + int(bl>>14)
			v[idx] += 1.0 / 1024
			cell := y/8*4 + x/8
			v[64+cell*3] += float32(r) / 65535 / 64
			v[64+cell*3+1] += float32(g) / 65535 / 64
			v[64+cell*3+2] += float32(bl) / 65535 / 64
			grid[y][x] = (0.299*float32(r) + 0.587*float32(g) + 0.114*float32(bl)) / 65535
		}
	}
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			cell := y/8*4 + x/8
			if x > 0 {
				v[112+cell*2] += float32(math.Abs(float64(grid[y][x]-grid[y][x-1]))) / 64
			}
			if y > 0 {
				v[112+cell*2+1] += float32(math.Abs(float64(grid[y][x]-grid[y-1][x]))) / 64
			}
		}
	}
	// Independently normalize feature families so color/spatial/edge signals
	// remain meaningful when placed in one vector.
	for _, part := range []struct {
		start, end int
		weight     float32
	}{{0, 64, 0.60}, {64, 112, 0.30}, {112, 144, 0.10}} {
		n := Normalize(v[part.start:part.end])
		for i := range n {
			v[part.start+i] = n[i] * part.weight
		}
	}
	return Normalize(v), nil
}
