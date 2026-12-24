package labelmaker

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// autoLengthTemplate is a 20 mm minimum label on 12 mm tape: 141 x 76 px.
func autoLengthTemplate(auto bool, objects ...map[string]interface{}) *TemplateData {
	list := make([]interface{}, len(objects))
	for i, o := range objects {
		list[i] = o
	}
	return &TemplateData{
		Width:  20,
		Height: 10.8,
		DPI:    180,
		CanvasData: map[string]interface{}{
			"autoLength": auto,
			keyObjects:   list,
		},
	}
}

func textObject(text, align string) map[string]interface{} {
	return map[string]interface{}{
		"type": "Textbox", "left": 8.0, "top": 4.0, "width": 40.0, "height": 18.0,
		"text": text, "fontSize": 16.0, "textAlign": align,
		"data": map[string]interface{}{"autofit": false, "wrap": true, "fixedWidth": 40.0},
	}
}

func renderImageOf(t *testing.T, tpl *TemplateData) image.Image {
	t.Helper()
	r, err := NewTemplateRenderer()
	require.NoError(t, err)
	data, err := r.RenderTemplate(RenderContext{Template: tpl, Entity: &EntityData{Name: "Box"}})
	require.NoError(t, err)
	img, err := png.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	return img
}

func inkRect(img image.Image) image.Rectangle {
	var ink image.Rectangle
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if r, _, _, _ := img.At(x, y).RGBA(); r < 0x8000 {
				ink = ink.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return ink
}

const longText = "A rather long bin name that will not fit"

func TestTapePresetHeights(t *testing.T) {
	for key, want := range map[string]struct{ tape, dots int }{
		"brother_tze_12mm": {12, 76},
		"brother_tze_24mm": {24, 128},
	} {
		preset := GetPresetByKey(key)
		require.NotNil(t, preset, key)
		assert.Equal(t, want.tape, preset.TapeMM, key)
		assert.Equal(t, want.dots, mmToPixels(preset.Height, 180), key)
		assert.True(t, preset.Continuous, key)
	}
}

func TestAutoLengthGrowsForLongText(t *testing.T) {
	img := renderImageOf(t, autoLengthTemplate(true, textObject(longText, "left")))
	ink := inkRect(img)

	assert.Greater(t, img.Bounds().Dx(), 300)
	assert.Equal(t, 76, img.Bounds().Dy())
	// left margin of 8 canvas px = 15 dots, repeated on the right
	assert.InDelta(t, 15, img.Bounds().Dx()-ink.Max.X, 4)
	assert.Less(t, ink.Dy(), 36, "text must stay on one line")
}

func TestAutoLengthKeepsMinimumWidth(t *testing.T) {
	img := renderImageOf(t, autoLengthTemplate(true, textObject("Hi", "left")))
	assert.Equal(t, mmToPixels(20, 180), img.Bounds().Dx())
}

func TestAutoLengthHonoursTypedLineBreaks(t *testing.T) {
	img := renderImageOf(t, autoLengthTemplate(true, textObject("Hi\nHi", "left")))
	assert.Greater(t, inkRect(img).Dy(), 36)
}

func TestAutoLengthCenteredTextStaysInside(t *testing.T) {
	for _, align := range []string{alignCenter, "right"} {
		img := renderImageOf(t, autoLengthTemplate(true, textObject(longText, align)))
		ink := inkRect(img)
		assert.GreaterOrEqual(t, ink.Min.X, 14, align)
		assert.Less(t, ink.Max.X, img.Bounds().Dx()-8, align)
	}
}

func TestAutoLengthCountsBarcodesAndRotatedBoxes(t *testing.T) {
	code := map[string]interface{}{
		"type": "Group", "left": 8.0, "top": 0.0, "width": 300.0, "height": 30.0,
		"data": map[string]interface{}{"type": "barcode", "format": "code128", "contentSource": "name"},
	}
	img := renderImageOf(t, autoLengthTemplate(true, code))
	assert.Equal(t, scaleCoord(308, 180)+scaleCoord(8, 180), img.Bounds().Dx())

	// Turned a quarter turn about its top-left corner, the box extends
	// leftwards from left and is only 30 canvas px wide.
	code["left"], code["angle"] = 200.0, 90.0
	code["width"] = 40.0
	img = renderImageOf(t, autoLengthTemplate(true, code))
	assert.InDelta(t, scaleCoord(200+170, 180), img.Bounds().Dx(), 2)
}

func TestAutoLengthOverLimitErrors(t *testing.T) {
	r, err := NewTemplateRenderer()
	require.NoError(t, err)
	tpl := autoLengthTemplate(true, textObject(strings.Repeat(longText, 40), "left"))
	_, err = r.RenderTemplate(RenderContext{Template: tpl})
	assert.ErrorContains(t, err, "longer than")
}

func TestNoAutoLengthUnchanged(t *testing.T) {
	img := renderImageOf(t, autoLengthTemplate(false, textObject(longText, "left")))
	assert.Equal(t, mmToPixels(20, 180), img.Bounds().Dx())
}

func TestPDFUsesRenderedWidth(t *testing.T) {
	r, err := NewTemplateRenderer()
	require.NoError(t, err)
	tpl := autoLengthTemplate(true, textObject(longText, "left"))
	pdf, err := r.RenderToPDFWithSheetLayout(tpl, []*EntityData{{}, {}}, DefaultPDFOptions(), nil)
	require.NoError(t, err)

	widthPt := float64(renderImageOf(t, tpl).Bounds().Dx()) * 72 / 180
	assert.Contains(t, string(pdf), "/MediaBox [0 0 "+fmt.Sprintf("%.2f", widthPt))
	assert.Equal(t, 2, bytes.Count(pdf, []byte("/Type /Page\n")))
}
