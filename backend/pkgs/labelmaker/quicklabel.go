package labelmaker

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"codeberg.org/go-pdf/fpdf"
	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/qr"
	"github.com/golang/freetype/truetype"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// Quick labels are small QR labels (typically on P-touch tape) generated
// without a template: a QR code linking to the item, optionally followed by
// the item's name and asset ID. The layout is computed once as vector
// geometry (QR modules as rectangles, text as glyph outlines) and rendered
// to SVG, PNG or PDF from that geometry, so all three outputs and the
// browser print are identical and need no fonts on the viewing side.

// QuickLabelPreset is a tape or label size for quick labels.
type QuickLabelPreset struct {
	Key         string  `json:"key"`
	Name        string  `json:"name"`
	Brand       string  `json:"brand"`
	TapeWidth   float64 `json:"tapeWidth"`   // label height in mm (tape width)
	Margin      float64 `json:"margin"`      // recommended margin in mm (non-printable edge of the printer)
	Length      float64 `json:"length"`      // default label length in mm, 0 = automatic
	Continuous  bool    `json:"continuous"`  // tape is cut to length
	Description string  `json:"description"` // human-readable description
}

// QuickLabelPresets lists the supported tapes. Brother P-touch TZe tapes
// print across nearly their full width minus about 1–3 mm per edge depending
// on the device; the margins below are safe defaults.
var QuickLabelPresets = []QuickLabelPreset{
	{Key: "ptouch_tze_9", Name: "TZe 9 mm", Brand: brandBrother, TapeWidth: 9, Margin: 1, Continuous: true, Description: "P-touch TZe tape, 9 mm"},
	{Key: "ptouch_tze_12", Name: "TZe 12 mm", Brand: brandBrother, TapeWidth: 12, Margin: 1.5, Continuous: true, Description: "P-touch TZe tape, 12 mm"},
	{Key: "ptouch_tze_18", Name: "TZe 18 mm", Brand: brandBrother, TapeWidth: 18, Margin: 2, Continuous: true, Description: "P-touch TZe tape, 18 mm"},
	{Key: "ptouch_tze_24", Name: "TZe 24 mm", Brand: brandBrother, TapeWidth: 24, Margin: 3, Continuous: true, Description: "P-touch TZe tape, 24 mm"},
	{Key: "ptouch_tze_36", Name: "TZe 36 mm", Brand: brandBrother, TapeWidth: 36, Margin: 3, Continuous: true, Description: "P-touch TZe tape, 36 mm"},
	{Key: "dk_29x90", Name: "DK-11201 29×90 mm", Brand: brandBrother, TapeWidth: 29, Margin: 1.5, Length: 90, Description: "QL die-cut address label"},
	{Key: "dk_62_continuous", Name: "DK-22205 62 mm", Brand: brandBrother, TapeWidth: 62, Margin: 3, Continuous: true, Description: "QL continuous paper tape, 62 mm"},
}

// GetQuickLabelPreset returns the preset with key, or nil.
func GetQuickLabelPreset(key string) *QuickLabelPreset {
	for i := range QuickLabelPresets {
		if QuickLabelPresets[i].Key == key {
			return &QuickLabelPresets[i]
		}
	}
	return nil
}

// QuickLabelOptions controls the layout. All lengths are in millimetres.
type QuickLabelOptions struct {
	// Height is the label height (tape width).
	Height float64
	// Width is the label length; 0 sizes it to the content.
	Width float64
	// Margin is the blank border on every side.
	Margin float64
	// QRSize is the edge length of the QR code; 0 uses the full height
	// inside the margins.
	QRSize float64
	// ErrorCorrection is L, M, Q or H.
	ErrorCorrection string
	// QuietZone is the white border around the QR code in modules.
	QuietZone int
	ShowName  bool
	ShowID    bool
	// FontSize caps the text size in points; 0 picks it from the height.
	FontSize float64
	// MaxLength limits automatic label lengths (default 100 mm).
	MaxLength float64
}

// QuickLabelData is the content of one label.
type QuickLabelData struct {
	Name    string
	AssetID string
	URL     string
}

// Limits keep requests bounded.
const (
	quickMinHeight    = 4.0
	quickMaxHeight    = 200.0
	quickMaxWidth     = 500.0
	quickMaxURLLength = 512
	quickDefaultMaxLn = 100.0
)

// Normalize validates the options and fills in defaults.
func (o *QuickLabelOptions) Normalize() error {
	if o.Height < quickMinHeight || o.Height > quickMaxHeight {
		return fmt.Errorf("label height must be between %.0f and %.0f mm", quickMinHeight, quickMaxHeight)
	}
	if o.Width < 0 || o.Width > quickMaxWidth {
		return fmt.Errorf("label length must be between 0 (automatic) and %.0f mm", quickMaxWidth)
	}
	if o.Margin < 0 || o.Margin*2 >= o.Height {
		return errors.New("margin must be positive and smaller than half the label height")
	}
	inner := o.Height - 2*o.Margin
	if o.QRSize <= 0 || o.QRSize > inner {
		o.QRSize = inner
	}
	if o.Width > 0 && o.QRSize > o.Width-2*o.Margin {
		o.QRSize = o.Width - 2*o.Margin
		if o.QRSize <= 0 {
			return errors.New("label is too short for the QR code")
		}
	}
	switch strings.ToUpper(o.ErrorCorrection) {
	case "":
		o.ErrorCorrection = "M"
	case "L", "M", "Q", "H":
		o.ErrorCorrection = strings.ToUpper(o.ErrorCorrection)
	default:
		return errors.New("error correction must be L, M, Q or H")
	}
	if o.QuietZone < 0 || o.QuietZone > 4 {
		return errors.New("quiet zone must be between 0 and 4 modules")
	}
	if o.FontSize < 0 || o.FontSize > 72 {
		return errors.New("font size must be between 0 (automatic) and 72 pt")
	}
	if o.MaxLength <= 0 {
		o.MaxLength = quickDefaultMaxLn
	}
	return nil
}

func eccLevel(s string) qr.ErrorCorrectionLevel {
	switch s {
	case "L":
		return qr.L
	case "Q":
		return qr.Q
	case "H":
		return qr.H
	default:
		return qr.M
	}
}

// QuickLabelURL builds the link encoded in a label: <base>/a/<asset id>
// without zero padding. compact upper-cases the scheme and host and the
// "/A/" segment so that the QR encoder can use its alphanumeric mode when
// the base has no lower-case path (≈45 % fewer bits than byte mode); the
// web app resolves both spellings. Without an asset ID the item link
// <base>/item/<id> is used.
func QuickLabelURL(base string, assetID int64, entityPath string, compact bool) (string, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("QR base URL must be an absolute http(s) URL")
	}
	if assetID <= 0 {
		return base + entityPath, nil
	}
	if !compact {
		return base + "/a/" + strconv.FormatInt(assetID, 10), nil
	}
	prefix := strings.ToUpper(u.Scheme + "://" + u.Host)
	return prefix + u.EscapedPath() + "/A/" + strconv.FormatInt(assetID, 10), nil
}

// ---------------------------------------------------------------------------
// Geometry

type qlPoint struct{ X, Y float64 }

// qlSeg is one path segment: 'M' move, 'L' line, 'Q' quadratic (P[0]
// control, P[1] end) or 'Z' close.
type qlSeg struct {
	Op byte
	P  [2]qlPoint
}

type qlRect struct{ X, Y, W, H float64 }

// QuickLabelLayout is the rendered geometry of one label in millimetres with
// the origin in the top left corner.
type QuickLabelLayout struct {
	Width, Height float64
	// Modules are the dark QR modules (merged per row).
	Modules []qlRect
	// Text holds the glyph outlines of all text lines.
	Text []qlSeg
	// QR geometry, used for pixel-snapped raster output.
	QRX, QRY, QRModule float64
	QRModules          int
	Title              string
}

var (
	qlFontsOnce sync.Once
	qlBold      *truetype.Font
	qlMedium    *truetype.Font
	qlFontErr   error
)

func quickFonts() (*truetype.Font, *truetype.Font, error) {
	qlFontsOnce.Do(func() {
		qlBold, qlFontErr = truetype.Parse(gobold.TTF)
		if qlFontErr != nil {
			return
		}
		qlMedium, qlFontErr = truetype.Parse(gomedium.TTF)
	})
	return qlBold, qlMedium, qlFontErr
}

const ptToMM = 25.4 / 72

// textWidth returns the advance width of s at em size em (mm).
func textWidth(f *truetype.Font, s string, em float64) float64 {
	scale := fixed.Int26_6(f.FUnitsPerEm())
	var w fixed.Int26_6
	prev := truetype.Index(0)
	for i, r := range s {
		idx := f.Index(r)
		if i > 0 {
			w += f.Kern(scale, prev, idx)
		}
		w += f.HMetric(scale, idx).AdvanceWidth
		prev = idx
	}
	return float64(w) / float64(f.FUnitsPerEm()) * em
}

// fitText shrinks em down to minEm to fit maxW, then truncates with an
// ellipsis. It returns the text and the em size used.
func fitText(f *truetype.Font, s string, em, minEm, maxW float64) (string, float64) {
	if maxW <= 0 {
		return "", em
	}
	if w := textWidth(f, s, em); w > maxW {
		em = math.Max(minEm, em*maxW/w)
	}
	if textWidth(f, s, em) <= maxW {
		return s, em
	}
	ell := "…"
	if f.Index('…') == 0 {
		ell = "..."
	}
	runes := []rune(s)
	for n := len(runes) - 1; n > 0; n-- {
		cand := strings.TrimRightFunc(string(runes[:n]), func(r rune) bool { return r == ' ' }) + ell
		if textWidth(f, cand, em) <= maxW {
			return cand, em
		}
	}
	return "", em
}

// appendText appends the outlines of s with its baseline at (x, y).
func appendText(dst []qlSeg, f *truetype.Font, s string, x, y, em float64) []qlSeg {
	upm := float64(f.FUnitsPerEm())
	scale := fixed.Int26_6(f.FUnitsPerEm())
	k := em / upm
	var gb truetype.GlyphBuf
	var pen float64
	prev := truetype.Index(0)
	for i, r := range s {
		idx := f.Index(r)
		if i > 0 {
			pen += float64(f.Kern(scale, prev, idx))
		}
		if err := gb.Load(f, scale, idx, 0); err == nil {
			ox := x + pen*k
			tr := func(p truetype.Point) qlPoint {
				return qlPoint{ox + float64(p.X)*k, y - float64(p.Y)*k}
			}
			start := 0
			for _, end := range gb.Ends {
				dst = appendContour(dst, gb.Points[start:end], tr)
				start = end
			}
		}
		pen += float64(f.HMetric(scale, idx).AdvanceWidth)
		prev = idx
	}
	return dst
}

// appendContour converts a TrueType contour (quadratic, with implied on-curve
// points between consecutive off-curve points) to path segments.
func appendContour(dst []qlSeg, pts []truetype.Point, tr func(truetype.Point) qlPoint) []qlSeg {
	n := len(pts)
	if n == 0 {
		return dst
	}
	on := func(p truetype.Point) bool { return p.Flags&0x01 != 0 }
	mid := func(a, b qlPoint) qlPoint { return qlPoint{(a.X + b.X) / 2, (a.Y + b.Y) / 2} }

	// Find a starting on-curve point (or synthesize one).
	startIdx := -1
	for i := range pts {
		if on(pts[i]) {
			startIdx = i
			break
		}
	}
	var start qlPoint
	if startIdx < 0 {
		start = mid(tr(pts[0]), tr(pts[n-1]))
		startIdx = 0
		dst = append(dst, qlSeg{Op: 'M', P: [2]qlPoint{start}})
		var ctrl *qlPoint
		for j := 0; j < n; j++ {
			p := tr(pts[j])
			if ctrl != nil {
				m := mid(*ctrl, p)
				dst = append(dst, qlSeg{Op: 'Q', P: [2]qlPoint{*ctrl, m}})
			}
			c := p
			ctrl = &c
		}
		dst = append(dst, qlSeg{Op: 'Q', P: [2]qlPoint{*ctrl, start}}, qlSeg{Op: 'Z'})
		return dst
	}

	start = tr(pts[startIdx])
	dst = append(dst, qlSeg{Op: 'M', P: [2]qlPoint{start}})
	var ctrl *qlPoint
	for j := 1; j <= n; j++ {
		p := pts[(startIdx+j)%n]
		tp := tr(p)
		if on(p) {
			if ctrl != nil {
				dst = append(dst, qlSeg{Op: 'Q', P: [2]qlPoint{*ctrl, tp}})
				ctrl = nil
			} else {
				dst = append(dst, qlSeg{Op: 'L', P: [2]qlPoint{tp}})
			}
			continue
		}
		if ctrl != nil {
			m := mid(*ctrl, tp)
			dst = append(dst, qlSeg{Op: 'Q', P: [2]qlPoint{*ctrl, m}})
		}
		c := tp
		ctrl = &c
	}
	if ctrl != nil {
		dst = append(dst, qlSeg{Op: 'Q', P: [2]qlPoint{*ctrl, start}})
	}
	return append(dst, qlSeg{Op: 'Z'})
}

// LayoutQuickLabel computes the geometry of one label. opts must be normalized.
func LayoutQuickLabel(opts QuickLabelOptions, data QuickLabelData) (*QuickLabelLayout, error) {
	if data.URL == "" {
		return nil, errors.New("label URL is empty")
	}
	if len(data.URL) > quickMaxURLLength {
		return nil, errors.New("label URL is too long")
	}
	bold, medium, err := quickFonts()
	if err != nil {
		return nil, err
	}

	code, err := qr.Encode(data.URL, eccLevel(opts.ErrorCorrection), qr.Auto)
	if err != nil {
		return nil, fmt.Errorf("encode QR code: %w", err)
	}
	n := code.Bounds().Dx()
	total := n + 2*opts.QuietZone
	module := opts.QRSize / float64(total)

	m := opts.Margin
	qrX := m
	qrY := (opts.Height - opts.QRSize) / 2
	lay := &QuickLabelLayout{
		Height:    opts.Height,
		QRX:       qrX + float64(opts.QuietZone)*module,
		QRY:       qrY + float64(opts.QuietZone)*module,
		QRModule:  module,
		QRModules: n,
		Title:     strings.TrimSpace(data.Name + " " + data.AssetID),
	}
	lay.Modules = qrModules(code, lay.QRX, lay.QRY, module)

	// Text block to the right of the QR code.
	type line struct {
		f    *truetype.Font
		text string
		em   float64
	}
	var lines []line
	name := strings.Join(strings.Fields(data.Name), " ")
	showName := opts.ShowName && name != ""
	showID := opts.ShowID && data.AssetID != ""

	gap := math.Max(1, opts.QRSize*0.08)
	textX := qrX + opts.QRSize + gap
	textH := opts.Height - 2*m
	maxW := opts.MaxLength - textX - m
	if opts.Width > 0 {
		maxW = opts.Width - textX - m
	}

	if (showName || showID) && maxW > 2 {
		var nameEm, idEm float64
		switch {
		case showName && showID:
			nameEm, idEm = textH*0.40, textH*0.30
		case showName:
			nameEm = textH * 0.48
		default:
			idEm = textH * 0.45
		}
		if opts.FontSize > 0 {
			nameEm = math.Min(nameEm, opts.FontSize*ptToMM)
			idEm = math.Min(idEm, opts.FontSize*ptToMM)
		}
		if showName {
			t, em := fitText(bold, name, nameEm, nameEm*0.6, maxW)
			if t != "" {
				lines = append(lines, line{bold, t, em})
			}
		}
		if showID {
			t, em := fitText(medium, data.AssetID, idEm, idEm*0.6, maxW)
			if t != "" {
				lines = append(lines, line{medium, t, em})
			}
		}
	}

	// Lines are laid out by cap height so the block centres optically.
	const capRatio = 0.70
	blockH := 0.0
	for i, l := range lines {
		blockH += l.em * capRatio
		if i > 0 {
			blockH += l.em * 0.45
		}
	}
	y := (opts.Height - blockH) / 2
	textRight := qrX + opts.QRSize
	for i, l := range lines {
		if i > 0 {
			y += l.em * 0.45
		}
		y += l.em * capRatio
		lay.Text = appendText(lay.Text, l.f, l.text, textX, y, l.em)
		textRight = math.Max(textRight, textX+textWidth(l.f, l.text, l.em))
	}

	switch {
	case opts.Width > 0:
		lay.Width = opts.Width
	default:
		lay.Width = math.Max(textRight+m, opts.Height)
	}
	if len(lines) == 0 && opts.Width == 0 {
		// A QR-only label: square, centred.
		lay.Width = opts.Height
	}
	return lay, nil
}

// qrModules returns the dark modules of code, merged into horizontal runs.
func qrModules(code barcode.Barcode, x0, y0, module float64) []qlRect {
	b := code.Bounds()
	var out []qlRect
	for y := b.Min.Y; y < b.Max.Y; y++ {
		run := -1
		for x := b.Min.X; x <= b.Max.X; x++ {
			dark := false
			if x < b.Max.X {
				r, _, _, _ := code.At(x, y).RGBA()
				dark = r < 0x8000
			}
			switch {
			case dark && run < 0:
				run = x
			case !dark && run >= 0:
				out = append(out, qlRect{
					X: x0 + float64(run-b.Min.X)*module,
					Y: y0 + float64(y-b.Min.Y)*module,
					W: float64(x-run) * module,
					H: module,
				})
				run = -1
			}
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Renderers

func f3(v float64) string {
	return strconv.FormatFloat(math.Round(v*1000)/1000, 'f', -1, 64)
}

// SVG renders the label as a standalone SVG document sized in millimetres.
func (l *QuickLabelLayout) SVG() []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%smm" height="%smm" viewBox="0 0 %s %s" shape-rendering="crispEdges">`,
		f3(l.Width), f3(l.Height), f3(l.Width), f3(l.Height))
	if l.Title != "" {
		b.WriteString("<title>")
		xmlEscape(&b, l.Title)
		b.WriteString("</title>")
	}
	fmt.Fprintf(&b, `<rect width="%s" height="%s" fill="#fff"/>`, f3(l.Width), f3(l.Height))
	if len(l.Modules) > 0 {
		b.WriteString(`<path fill="#000" d="`)
		for _, r := range l.Modules {
			fmt.Fprintf(&b, "M%s %sh%sv%sh-%sz", f3(r.X), f3(r.Y), f3(r.W), f3(r.H), f3(r.W))
		}
		b.WriteString(`"/>`)
	}
	if len(l.Text) > 0 {
		b.WriteString(`<path fill="#000" shape-rendering="geometricPrecision" d="`)
		for _, s := range l.Text {
			switch s.Op {
			case 'M', 'L':
				fmt.Fprintf(&b, "%c%s %s", s.Op, f3(s.P[0].X), f3(s.P[0].Y))
			case 'Q':
				fmt.Fprintf(&b, "Q%s %s %s %s", f3(s.P[0].X), f3(s.P[0].Y), f3(s.P[1].X), f3(s.P[1].Y))
			case 'Z':
				b.WriteByte('Z')
			}
		}
		b.WriteString(`"/>`)
	}
	b.WriteString("</svg>")
	return b.Bytes()
}

func xmlEscape(b *bytes.Buffer, s string) {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	b.WriteString(r.Replace(s))
}

// PNG renders the label at dpi. QR modules are snapped to whole pixels so
// thermal printers reproduce them sharply.
func (l *QuickLabelLayout) PNG(dpi int) ([]byte, error) {
	if dpi < 72 || dpi > 1200 {
		return nil, errors.New("dpi must be between 72 and 1200")
	}
	px := float64(dpi) / 25.4
	w := int(math.Round(l.Width * px))
	h := int(math.Round(l.Height * px))
	if w <= 0 || h <= 0 || w*h > 40_000_000 {
		return nil, errors.New("label is too large to rasterize")
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)

	// QR: integer module size, centred on the vector position.
	modPx := int(math.Floor(l.QRModule * px))
	if modPx < 1 {
		modPx = 1
	}
	qrPx := modPx * l.QRModules
	cx := (l.QRX + l.QRModule*float64(l.QRModules)/2) * px
	cy := (l.QRY + l.QRModule*float64(l.QRModules)/2) * px
	ox := int(math.Round(cx - float64(qrPx)/2))
	oy := int(math.Round(cy - float64(qrPx)/2))
	for _, r := range l.Modules {
		mx := int(math.Round((r.X - l.QRX) / l.QRModule))
		my := int(math.Round((r.Y - l.QRY) / l.QRModule))
		mw := int(math.Round(r.W / l.QRModule))
		rect := image.Rect(ox+mx*modPx, oy+my*modPx, ox+(mx+mw)*modPx, oy+(my+1)*modPx)
		draw.Draw(img, rect, image.Black, image.Point{}, draw.Src)
	}

	if len(l.Text) > 0 {
		ras := vector.NewRasterizer(w, h)
		for _, s := range l.Text {
			switch s.Op {
			case 'M':
				ras.MoveTo(float32(s.P[0].X*px), float32(s.P[0].Y*px))
			case 'L':
				ras.LineTo(float32(s.P[0].X*px), float32(s.P[0].Y*px))
			case 'Q':
				ras.QuadTo(float32(s.P[0].X*px), float32(s.P[0].Y*px), float32(s.P[1].X*px), float32(s.P[1].Y*px))
			case 'Z':
				ras.ClosePath()
			}
		}
		ras.Draw(img, img.Bounds(), image.NewUniform(color.Black), image.Point{})
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// QuickLabelsPDF renders labels into one PDF with one page per label, each
// page exactly the size of its label, for printing on tape printers.
func QuickLabelsPDF(labels []*QuickLabelLayout) ([]byte, error) {
	if len(labels) == 0 {
		return nil, errors.New("no labels")
	}
	first := labels[0]
	pdf := fpdf.NewCustom(&fpdf.InitType{
		OrientationStr: "P",
		UnitStr:        "mm",
		Size:           fpdf.SizeType{Wd: first.Width, Ht: first.Height},
	})
	pdf.SetMargins(0, 0, 0)
	pdf.SetAutoPageBreak(false, 0)
	pdf.SetCreator("Homebox", true)
	pdf.SetTitle("Labels", true)
	pdf.SetFillColor(0, 0, 0)

	for _, l := range labels {
		orientation := "P"
		size := fpdf.SizeType{Wd: l.Width, Ht: l.Height}
		if l.Width > l.Height {
			// fpdf expects portrait dimensions with an orientation flag.
			orientation = "L"
			size = fpdf.SizeType{Wd: l.Height, Ht: l.Width}
		}
		pdf.AddPageFormat(orientation, size)
		for _, r := range l.Modules {
			pdf.Rect(r.X, r.Y, r.W, r.H, "F")
		}
		if len(l.Text) > 0 {
			for _, s := range l.Text {
				switch s.Op {
				case 'M':
					pdf.MoveTo(s.P[0].X, s.P[0].Y)
				case 'L':
					pdf.LineTo(s.P[0].X, s.P[0].Y)
				case 'Q':
					pdf.CurveTo(s.P[0].X, s.P[0].Y, s.P[1].X, s.P[1].Y)
				case 'Z':
					pdf.ClosePath()
				}
			}
			pdf.DrawPath("F")
		}
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
