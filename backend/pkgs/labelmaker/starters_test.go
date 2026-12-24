package labelmaker

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The editor's starter templates, shared with the frontend so that what ships
// is what is tested.
const startersPath = "../../../frontend/components/LabelTemplate/starters.json"

func isInk(img image.Image, x, y int) bool {
	gray, _ := color.GrayModel.Convert(img.At(x, y)).(color.Gray)
	return gray.Y < 0x80
}

// shortestRun is the narrowest black run on a row between two columns.
func shortestRun(img image.Image, y, from, to int) int {
	shortest, run := 0, 0
	for x := from; x <= to; x++ {
		if x < to && isInk(img, x, y) {
			run++
			continue
		}
		if run > 0 && (shortest == 0 || run < shortest) {
			shortest = run
		}
		run = 0
	}
	return shortest
}

func TestStarterTemplatesRender(t *testing.T) {
	raw, err := os.ReadFile(startersPath)
	require.NoError(t, err)
	var starters []struct {
		Key        string                 `json:"key"`
		Preset     string                 `json:"preset"`
		Width      float64                `json:"width"`
		Height     float64                `json:"height"`
		DPI        int                    `json:"dpi"`
		CanvasData map[string]interface{} `json:"canvasData"`
	}
	require.NoError(t, json.Unmarshal(raw, &starters))
	require.Len(t, starters, 3)

	r, err := NewTemplateRenderer()
	require.NoError(t, err)
	entity := &EntityData{
		AssetID:     "000-835",
		ItemURL:     "https://homebox.example.com/item/00000000-0000-0000-0000-000000000001",
		LocationURL: "https://homebox.example.com/location/00000000-0000-0000-0000-000000000002",
	}

	for _, s := range starters {
		t.Run(s.Key, func(t *testing.T) {
			preset := GetPresetByKey(s.Preset)
			require.NotNil(t, preset)
			assert.InDelta(t, preset.Height, s.Height, 0.001)

			data, err := r.RenderTemplate(RenderContext{
				Entity:   entity,
				Template: &TemplateData{Width: s.Width, Height: s.Height, DPI: s.DPI, CanvasData: s.CanvasData},
			})
			require.NoError(t, err)
			img, err := png.Decode(bytes.NewReader(data))
			require.NoError(t, err)
			if dir := os.Getenv("STARTER_OUT"); dir != "" {
				require.NoError(t, os.WriteFile(dir+"/"+s.Key+".png", data, 0o600))
			}
			ink := inkRect(img)
			// Keep a clear margin at the right end.
			assert.Less(t, ink.Max.X, img.Bounds().Dx()-5)

			switch s.Key {
			case "asset_tag":
				assert.Equal(t, 76, img.Bounds().Dy())
				// P-touch Editor prints only the middle 70 dots of 12 mm tape.
				assert.GreaterOrEqual(t, ink.Min.Y, 3)
				assert.LessOrEqual(t, ink.Max.Y, 73)
				// The QR code's finder pattern is 7 modules of 2 dots.
				assert.Equal(t, 14, shortestRun(img, ink.Min.Y, 0, 30))
			case "bin_barcode":
				assert.Equal(t, 76, img.Bounds().Dy())
				assert.GreaterOrEqual(t, ink.Min.Y, 3)
				assert.LessOrEqual(t, ink.Max.Y, 73)
				assert.Equal(t, 4, shortestRun(img, 25, 0, img.Bounds().Dx()))
			case "bin_qr":
				assert.Equal(t, 128, img.Bounds().Dy())
				qr := inkRect(img.(interface {
					SubImage(image.Rectangle) image.Image
				}).SubImage(image.Rect(0, 0, 135, 128)))
				// 33 modules of 3 dots.
				assert.Equal(t, 99, qr.Dx())
				assert.Equal(t, 99, qr.Dy())
			}
		})
	}
}
