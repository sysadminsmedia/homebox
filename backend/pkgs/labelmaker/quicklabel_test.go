package labelmaker

import (
	"bytes"
	"encoding/xml"
	"image/png"
	"math"
	"strings"
	"testing"

	"github.com/boombuler/barcode/qr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQuickLabelURL(t *testing.T) {
	tests := []struct {
		name    string
		base    string
		asset   int64
		compact bool
		want    string
		wantErr bool
	}{
		{"plain", "https://hb.example.com/", 42, false, "https://hb.example.com/a/42", false},
		{"compact", "https://hb.example.com", 42, true, "HTTPS://HB.EXAMPLE.COM/A/42", false},
		{"compact keeps sub-path case", "https://example.com/homebox", 7, true, "HTTPS://EXAMPLE.COM/homebox/A/7", false},
		{"no asset id uses entity path", "http://10.0.0.2:7745", 0, true, "http://10.0.0.2:7745/item/abc", false},
		{"rejects relative", "/a", 1, false, "", true},
		{"rejects javascript", "javascript:alert(1)", 1, false, "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := QuickLabelURL(tc.base, tc.asset, "/item/abc", tc.compact)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

// The compact form must be encodable in alphanumeric mode, which makes the
// code smaller: for the same data and level the compact code may not have
// more modules than the plain one.
func TestQuickLabelCompactURLIsSmaller(t *testing.T) {
	plain, _ := QuickLabelURL("https://inventory.example.com", 123456, "", false)
	compact, _ := QuickLabelURL("https://inventory.example.com", 123456, "", true)
	p, err := qr.Encode(plain, qr.M, qr.Auto)
	require.NoError(t, err)
	c, err := qr.Encode(compact, qr.M, qr.Auto)
	require.NoError(t, err)
	assert.Less(t, c.Bounds().Dx(), p.Bounds().Dx())
}

func TestQuickLabelOptionsNormalize(t *testing.T) {
	o := QuickLabelOptions{Height: 12, Margin: 1.5}
	require.NoError(t, o.Normalize())
	assert.InDelta(t, 9.0, o.QRSize, 1e-9, "QR fills the printable height")
	assert.Equal(t, "M", o.ErrorCorrection)

	bad := []QuickLabelOptions{
		{Height: 2},
		{Height: 12, Margin: 6},
		{Height: 12, Margin: 1, ErrorCorrection: "X"},
		{Height: 12, Margin: 1, Width: 1000},
		{Height: 12, Margin: 1, QuietZone: 9},
	}
	for _, b := range bad {
		assert.Error(t, b.Normalize(), "%+v", b)
	}
}

func layoutFor(t *testing.T, o QuickLabelOptions, d QuickLabelData) *QuickLabelLayout {
	t.Helper()
	require.NoError(t, o.Normalize())
	l, err := LayoutQuickLabel(o, d)
	require.NoError(t, err)
	return l
}

func TestQuickLabelLayoutTapes(t *testing.T) {
	data := QuickLabelData{Name: "Akku-Bohrschrauber Größe M", AssetID: "000-042", URL: "HTTPS://HB.EXAMPLE.COM/A/42"}
	for _, key := range []string{"ptouch_tze_12", "ptouch_tze_18", "ptouch_tze_24"} {
		t.Run(key, func(t *testing.T) {
			p := GetQuickLabelPreset(key)
			require.NotNil(t, p)
			l := layoutFor(t, QuickLabelOptions{Height: p.TapeWidth, Margin: p.Margin, ShowName: true, ShowID: true}, data)
			assert.Equal(t, p.TapeWidth, l.Height)
			assert.Greater(t, l.Width, l.Height, "text extends the label")
			assert.NotEmpty(t, l.Modules)
			assert.NotEmpty(t, l.Text)

			// Everything stays inside the label and its margins.
			for _, r := range l.Modules {
				assert.GreaterOrEqual(t, r.X, p.Margin-1e-6)
				assert.LessOrEqual(t, r.Y+r.H, l.Height-p.Margin+1e-6)
			}
			for _, s := range l.Text {
				if s.Op == 'Z' {
					continue
				}
				assert.LessOrEqual(t, s.P[0].X, l.Width-p.Margin+0.05)
				assert.GreaterOrEqual(t, s.P[0].Y, 0.0)
				assert.LessOrEqual(t, s.P[0].Y, l.Height)
			}
		})
	}
}

func TestQuickLabelQROnlyIsSquare(t *testing.T) {
	l := layoutFor(t, QuickLabelOptions{Height: 12, Margin: 1}, QuickLabelData{Name: "x", URL: "HTTPS://X.Y/A/1"})
	assert.Equal(t, 12.0, l.Width)
	assert.Empty(t, l.Text)
}

func TestQuickLabelFixedWidthTruncates(t *testing.T) {
	long := strings.Repeat("Very long item name ", 10)
	l := layoutFor(t, QuickLabelOptions{Height: 12, Margin: 1, Width: 40, ShowName: true}, QuickLabelData{Name: long, URL: "HTTPS://X.Y/A/1"})
	assert.Equal(t, 40.0, l.Width)
	maxX := 0.0
	for _, s := range l.Text {
		if s.Op != 'Z' {
			maxX = math.Max(maxX, s.P[0].X)
		}
	}
	assert.LessOrEqual(t, maxX, 39.05)
}

func TestQuickLabelModulesMatchQRCode(t *testing.T) {
	url := "HTTPS://HB.EXAMPLE.COM/A/42"
	l := layoutFor(t, QuickLabelOptions{Height: 24, Margin: 3, ErrorCorrection: "H"}, QuickLabelData{URL: url})
	code, err := qr.Encode(url, qr.H, qr.Auto)
	require.NoError(t, err)
	assert.Equal(t, code.Bounds().Dx(), l.QRModules)

	dark := 0
	for y := 0; y < code.Bounds().Dy(); y++ {
		for x := 0; x < code.Bounds().Dx(); x++ {
			if r, _, _, _ := code.At(x, y).RGBA(); r < 0x8000 {
				dark++
			}
		}
	}
	covered := 0.0
	for _, r := range l.Modules {
		covered += r.W / l.QRModule
	}
	assert.InDelta(t, float64(dark), covered, 1e-6)
}

func TestQuickLabelRenderers(t *testing.T) {
	l := layoutFor(t, QuickLabelOptions{Height: 18, Margin: 2, ShowName: true, ShowID: true},
		QuickLabelData{Name: "Kabeltrommel <&>", AssetID: "000-007", URL: "HTTPS://HB.EXAMPLE.COM/A/7"})

	t.Run("svg", func(t *testing.T) {
		svg := l.SVG()
		var doc struct {
			XMLName xml.Name
			Width   string `xml:"width,attr"`
			Height  string `xml:"height,attr"`
		}
		require.NoError(t, xml.Unmarshal(svg, &doc))
		assert.Equal(t, "svg", doc.XMLName.Local)
		assert.Equal(t, "18mm", doc.Height)
		assert.Contains(t, string(svg), "Kabeltrommel &lt;&amp;&gt;")
	})

	t.Run("png", func(t *testing.T) {
		data, err := l.PNG(300)
		require.NoError(t, err)
		img, err := png.Decode(bytes.NewReader(data))
		require.NoError(t, err)
		assert.Equal(t, int(math.Round(18*300/25.4)), img.Bounds().Dy())
		_, err = l.PNG(10)
		assert.Error(t, err)
	})

	t.Run("pdf", func(t *testing.T) {
		data, err := QuickLabelsPDF([]*QuickLabelLayout{l, l})
		require.NoError(t, err)
		assert.True(t, bytes.HasPrefix(data, []byte("%PDF-")))
		assert.Equal(t, 2, bytes.Count(data, []byte("/Type /Page\n")))
	})
}
