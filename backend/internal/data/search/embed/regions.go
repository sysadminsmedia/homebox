package embed

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"math"
	"sort"
)

// Region is a normalized bounding box in the original image's coordinate space.
type Region struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Score  float64 `json:"score,omitempty"`
}

func (r Region) Valid() bool {
	for _, v := range []float64{r.X, r.Y, r.Width, r.Height, r.Score} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return r.X >= 0 && r.Y >= 0 && r.Width >= .05 && r.Height >= .05 && r.X+r.Width <= 1.000001 && r.Y+r.Height <= 1.000001
}

type RegionProvider interface {
	Regions(context.Context, []byte) ([]Region, error)
}

// GroundedRegionProvider optionally supports language-conditioned detection.
// The prompt is the sanitized inventory object's identity, never the user query.
type GroundedRegionProvider interface {
	RegionsForIdentity(context.Context, []byte, string) ([]Region, error)
}
type identityRegions struct {
	provider GroundedRegionProvider
	identity string
}

func (p identityRegions) Regions(ctx context.Context, data []byte) ([]Region, error) {
	return p.provider.RegionsForIdentity(ctx, data, p.identity)
}
func WithIdentityRegions(provider RegionProvider, identity string) RegionProvider {
	if p, ok := provider.(GroundedRegionProvider); ok && identity != "" {
		return identityRegions{p, identity}
	}
	return provider
}

func decodeBoundedImage(data []byte) (image.Image, error) {
	if len(data) == 0 || len(data) > MaxImageBytes {
		return nil, fmt.Errorf("invalid image size")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width) > maxImagePixels/int64(cfg.Height) {
		return nil, fmt.Errorf("invalid or oversized image")
	}
	im, _, err := image.Decode(bytes.NewReader(data))
	return im, err
}

// GeometricRegions identifies pixels that differ from the border average as a
// cheap foreground proxy, and offers overlapping central/side crops. This is
// deterministic and local; it is NOT object detection or segmentation.
func GeometricRegions(im image.Image) []Region {
	b := im.Bounds()
	var border [3]float64
	count := 0.0
	rgb := func(x, y int) [3]float64 {
		r, g, b, _ := im.At(x, y).RGBA()
		return [3]float64{float64(r) / 65535, float64(g) / 65535, float64(b) / 65535}
	}
	for i := 0; i < 32; i++ {
		x, y := b.Min.X+(2*i+1)*b.Dx()/64, b.Min.Y+(2*i+1)*b.Dy()/64
		for _, p := range [][2]int{{x, b.Min.Y}, {x, b.Max.Y - 1}, {b.Min.X, y}, {b.Max.X - 1, y}} {
			v := rgb(p[0], p[1])
			for j := range border {
				border[j] += v[j]
			}
			count++
		}
	}
	for i := range border {
		border[i] /= count
	}
	minX, minY, maxX, maxY := 32, 32, -1, -1
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			v := rgb(b.Min.X+(2*x+1)*b.Dx()/64, b.Min.Y+(2*y+1)*b.Dy()/64)
			d := 0.0
			for j := range border {
				d += math.Abs(v[j] - border[j])
			}
			if d > .45 {
				minX = min(minX, x)
				maxX = max(maxX, x)
				minY = min(minY, y)
				maxY = max(maxY, y)
			}
		}
	}
	var regions []Region
	if maxX >= minX && maxY >= minY {
		x, y := float64(max(0, minX-1))/32, float64(max(0, minY-1))/32
		w, h := float64(min(32, maxX+2))/32-x, float64(min(32, maxY+2))/32-y
		if w*h < .9 {
			regions = append(regions, Region{X: x, Y: y, Width: w, Height: h, Score: 1})
		}
	}
	regions = append(regions, Region{X: .15, Y: .15, Width: .7, Height: .7, Score: .5})
	if b.Dx() >= b.Dy() {
		regions = append(regions, Region{X: 0, Y: .1, Width: .6, Height: .8, Score: .3}, Region{X: .4, Y: .1, Width: .6, Height: .8, Score: .3})
	} else {
		regions = append(regions, Region{X: .1, Y: 0, Width: .8, Height: .6, Score: .3}, Region{X: .1, Y: .4, Width: .8, Height: .6, Score: .3})
	}
	return regions
}

func cropImage(im image.Image, region Region) ([]byte, error) {
	if !region.Valid() {
		return nil, fmt.Errorf("invalid normalized crop")
	}
	b := im.Bounds()
	x0 := b.Min.X + int(region.X*float64(b.Dx()))
	y0 := b.Min.Y + int(region.Y*float64(b.Dy()))
	x1 := min(b.Max.X, b.Min.X+int(math.Ceil((region.X+region.Width)*float64(b.Dx()))))
	y1 := min(b.Max.Y, b.Min.Y+int(math.Ceil((region.Y+region.Height)*float64(b.Dy()))))
	if x1 <= x0 || y1 <= y0 {
		return nil, fmt.Errorf("empty crop")
	}
	// Downsample crops to at most 512x512, preserving aspect, before PNG
	// encoding to limit data and provider costs. Whole photo is untouched.
	scale := math.Min(1, 512/math.Max(float64(x1-x0), float64(y1-y0)))
	w, h := max(1, int(float64(x1-x0)*scale)), max(1, int(float64(y1-y0)*scale))
	crop := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			crop.Set(x, y, im.At(x0+x*(x1-x0)/w, y0+y*(y1-y0)/h))
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, crop); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func CropImage(data []byte, region Region) ([]byte, error) {
	im, err := decodeBoundedImage(data)
	if err != nil {
		return nil, err
	}
	return cropImage(im, region)
}

// RegionImages returns the whole original and at most maxCrops distinct
// valid bounded crops. An unavailable detector degrades to local geometry.
func RegionImages(ctx context.Context, data []byte, maxCrops int, detector RegionProvider) ([][]byte, error) {
	return regionImages(ctx, data, maxCrops, detector, false, BackgroundInference(ctx))
}

// PersistentRegionImages leaves transient detector errors retryable rather
// than permanently caching fallback regions under a detector's model identity.
func PersistentRegionImages(ctx context.Context, data []byte, maxCrops int, detector RegionProvider) ([][]byte, error) {
	return regionImages(ctx, data, maxCrops, detector, true, true)
}

// GroundedRegionImages retains geometric fallback for unavailable custom
// detectors, but leaves a rate-limited photo pending for a later pass.
func GroundedRegionImages(ctx context.Context, data []byte, maxCrops int, detector RegionProvider) ([][]byte, error) {
	return regionImages(ctx, data, maxCrops, detector, false, true)
}

func regionImages(ctx context.Context, data []byte, maxCrops int, detector RegionProvider, requireDetector, preserveRateLimit bool) ([][]byte, error) {
	im, err := decodeBoundedImage(data)
	if err != nil {
		return nil, err
	}
	out := [][]byte{data}
	if maxCrops <= 0 {
		return out, nil
	}
	maxCrops = min(maxCrops, 8)
	var regions []Region
	if detector != nil {
		regions, err = detector.Regions(ctx, data)
		if err != nil && (requireDetector || preserveRateLimit && IsRateLimited(err)) {
			return nil, err
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	regions = append(regions, GeometricRegions(im)...)
	sort.SliceStable(regions, func(i, j int) bool { return regions[i].Score > regions[j].Score })
	seen := []Region{}
	for _, r := range regions {
		if len(out) > maxCrops {
			break
		}
		if !r.Valid() || r.Width*r.Height > .94 {
			continue
		}
		duplicate := false
		for _, s := range seen {
			if math.Abs(r.X-s.X)+math.Abs(r.Y-s.Y)+math.Abs(r.Width-s.Width)+math.Abs(r.Height-s.Height) < .1 {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		crop, err := cropImage(im, r)
		if err != nil {
			continue
		}
		seen = append(seen, r)
		out = append(out, crop)
	}
	return out, nil
}

// BestRegionScore keeps the whole-image match and max relevant crop match.
// A small crop penalty avoids letting tiny incidental regions always dominate.
func BestRegionScore(query []float32, vectors [][]float32) float32 {
	best := float32(-1)
	for i, v := range vectors {
		score, err := Dot(query, v)
		if err != nil {
			continue
		}
		if i > 0 {
			score -= .03
		}
		if score > best {
			best = score
		}
	}
	return best
}
