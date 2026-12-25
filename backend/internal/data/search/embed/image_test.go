package embed

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func fixtureImage(t *testing.T, c color.Color) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			im.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, im))
	return b.Bytes()
}
func TestLocalImageEmbedding(t *testing.T) {
	p := LocalImageProvider{}
	ctx := context.Background()
	red := fixtureImage(t, color.RGBA{255, 0, 0, 255})
	blue := fixtureImage(t, color.RGBA{0, 0, 255, 255})
	a, err := p.EmbedImage(ctx, red)
	require.NoError(t, err)
	b, err := p.EmbedImage(ctx, blue)
	require.NoError(t, err)
	self, err := Dot(a, a)
	require.NoError(t, err)
	require.InDelta(t, 1, self, 0.0001)
	different, err := Dot(a, b)
	require.NoError(t, err)
	require.Less(t, different, float32(.5))
	_, err = p.EmbedImage(ctx, []byte("not-image"))
	require.Error(t, err)
	_, err = p.EmbedImage(ctx, make([]byte, MaxImageBytes+1))
	require.Error(t, err)
	c, cancel := context.WithCancel(ctx)
	cancel()
	_, err = p.EmbedImage(c, red)
	require.Error(t, err)
}
func TestHTTPImageEmbedding(t *testing.T) {
	data := fixtureImage(t, color.White)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model       string `json:"model"`
			ImageBase64 string `json:"imageBase64"`
		}
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		assert.Equal(t, "clip-test", body.Model)
		actual, err := base64.StdEncoding.DecodeString(body.ImageBase64)
		assert.NoError(t, err)
		assert.Equal(t, data, actual)
		assert.Equal(t, "Bearer dummy", r.Header.Get("Authorization"))
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "clip-test", testEmbeddingKey: []float32{3, 4}})
	}))
	defer server.Close()
	p := NewHTTPImageProvider(config.EmbeddingConf{ImageEndpoint: server.URL, ImageModel: "clip-test", ImageDimensions: 2, ImageAPIKey: "dummy"})
	v, err := p.EmbedImage(context.Background(), data)
	require.NoError(t, err)
	require.InDelta(t, .6, v[0], .001)
	require.InDelta(t, .8, v[1], .001)
	p.dimensions = 3
	_, err = p.EmbedImage(context.Background(), data)
	require.Error(t, err)
	p.endpoint = server.URL + "/unavailable"
	p.client.Transport = nil // restore only in local synthetic test
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, server.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	p.endpoint = redirect.URL
	_, err = p.EmbedImage(context.Background(), data)
	require.ErrorContains(t, err, "307")
}

func TestImageRegionClutter(t *testing.T) {
	ctx := context.Background()
	p := LocalImageProvider{}
	target := fixtureImage(t, color.RGBA{255, 0, 0, 255})
	q, err := p.EmbedImage(ctx, target)
	require.NoError(t, err)
	img := image.NewRGBA(image.Rect(0, 0, 128, 128))
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			c := color.RGBA{0, 0, 255, 255}
			if x >= 48 && x < 80 && y >= 48 && y < 80 {
				c = color.RGBA{255, 0, 0, 255}
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, img))
	regions, err := RegionImages(ctx, b.Bytes(), 3, nil)
	require.NoError(t, err)
	require.LessOrEqual(t, len(regions), 4)
	vs := [][]float32{}
	for _, r := range regions {
		v, err := p.EmbedImage(ctx, r)
		require.NoError(t, err)
		vs = append(vs, v)
	}
	whole, _ := Dot(q, vs[0])
	best := BestRegionScore(q, vs)
	require.Greater(t, best, whole+.1, "foreground crop should improve retrieval of cluttered synthetic object")
	crop, err := CropImage(b.Bytes(), Region{X: .375, Y: .375, Width: .25, Height: .25})
	require.NoError(t, err)
	v, err := p.EmbedImage(ctx, crop)
	require.NoError(t, err)
	score, _ := Dot(q, v)
	require.InDelta(t, 1, score, .001)
	_, err = CropImage(b.Bytes(), Region{X: .9, Y: .9, Width: .4, Height: .4})
	require.Error(t, err)
}

func TestDetectorContract(t *testing.T) {
	data := fixtureImage(t, color.White)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "detector", "boxes": []Region{
			{X: .2, Y: .2, Width: .3, Height: .3, Score: .9}, {X: 2, Y: 0, Width: .5, Height: .5},
		}})
	}))
	defer server.Close()
	det := NewHTTPRegionProvider(config.EmbeddingConf{ImageRegionEndpoint: server.URL, ImageRegionModel: "detector"})
	got, err := det.Regions(context.Background(), data)
	require.NoError(t, err)
	require.Len(t, got, 1)
	regions, err := RegionImages(context.Background(), data, 1, det)
	require.NoError(t, err)
	require.Len(t, regions, 2)
}

func TestGroundedDetectorContract(t *testing.T) {
	data := fixtureImage(t, color.White)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input map[string]string
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&input))
		assert.Equal(t, "grounded-detector", input["model"])
		assert.Equal(t, "synthetic target object", input["text"])
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "grounded-detector", "boxes": []Region{
			{X: .2, Y: .2, Width: .3, Height: .3, Score: .9},
		}})
	}))
	defer server.Close()
	p := NewHTTPRegionProvider(config.EmbeddingConf{ImageRegionEndpoint: server.URL, ImageRegionModel: "grounded-detector"})
	regions, err := WithIdentityRegions(p, "synthetic target object").Regions(context.Background(), data)
	require.NoError(t, err)
	require.Len(t, regions, 1)
	require.InDelta(t, 1.9, regions[0].Score, .001)
}
