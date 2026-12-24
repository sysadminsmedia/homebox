package helpers

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const (
	chartWidth        = 900
	chartHeight       = 500
	chartMarginTop    = 50
	chartMarginRight  = 30
	chartMarginBottom = 110
	chartMarginLeft   = 90
)

var (
	chartFontOnce sync.Once
	chartTTFont   *opentype.Font
	chartFontErr  error

	colorWhite = color.RGBA{255, 255, 255, 255}
	colorBlue  = color.RGBA{59, 130, 246, 255}
	colorAxis  = color.RGBA{156, 163, 175, 255}
	colorTitle = color.RGBA{17, 24, 39, 255}
	colorLabel = color.RGBA{31, 41, 55, 255}
)

func getChartFont() (*opentype.Font, error) {
	chartFontOnce.Do(func() {
		chartTTFont, chartFontErr = opentype.Parse(goregular.TTF)
	})
	return chartTTFont, chartFontErr
}

func makeFace(size float64) (font.Face, error) {
	f, err := getChartFont()
	if err != nil {
		return nil, err
	}
	return opentype.NewFace(f, &opentype.FaceOptions{
		Size:    size,
		DPI:     72,
		Hinting: font.HintingFull,
	})
}

func truncateChartLabel(label string) string {
	r := []rune(label)
	if len(r) > 14 {
		return string(r[:13]) + "..."
	}
	return label
}

func formatMoney(value float64) string {
	return fmt.Sprintf("%.0f", math.Round(value))
}

func drawRect(img *image.RGBA, x, y, w, h int, c color.RGBA) {
	if w <= 0 || h <= 0 {
		return
	}
	r := image.Rect(x, y, x+w, y+h).Intersect(img.Bounds())
	draw.Draw(img, r, &image.Uniform{C: c}, image.Point{}, draw.Src)
}

func drawLine(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA, thickness int) {
	dx := math.Abs(float64(x1 - x0))
	dy := math.Abs(float64(y1 - y0))
	steps := int(math.Max(dx, dy))
	if steps == 0 {
		drawRect(img, x0, y0, thickness, thickness, c)
		return
	}
	sx := float64(x1-x0) / float64(steps)
	sy := float64(y1-y0) / float64(steps)
	half := thickness / 2
	for i := 0; i <= steps; i++ {
		px := int(math.Round(float64(x0) + float64(i)*sx))
		py := int(math.Round(float64(y0) + float64(i)*sy))
		drawRect(img, px-half, py-half, thickness, thickness, c)
	}
}

func drawCircle(img *image.RGBA, cx, cy, r int, c color.RGBA) {
	b := img.Bounds()
	for y := cy - r; y <= cy+r; y++ {
		for x := cx - r; x <= cx+r; x++ {
			if (x-cx)*(x-cx)+(y-cy)*(y-cy) <= r*r && (image.Point{X: x, Y: y}).In(b) {
				img.SetRGBA(x, y, c)
			}
		}
	}
}

func drawTextCentered(img *image.RGBA, face font.Face, text string, centerX, baselineY int, c color.RGBA) {
	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(c),
		Face: face,
	}
	width := d.MeasureString(text).Round()
	d.Dot = fixed.P(centerX-width/2, baselineY)
	d.DrawString(text)
}

// drawTextRotated renders text onto a small buffer and blits it rotated by
// -40 degrees so its top-right corner anchors at (anchorX, anchorY).
func drawTextRotated(img *image.RGBA, face font.Face, text string, anchorX, anchorY int, c color.RGBA) {
	d := &font.Drawer{Face: face}
	tw := d.MeasureString(text).Ceil() + 4
	th := face.Metrics().Height.Ceil() + 4
	if tw <= 0 || th <= 0 {
		return
	}
	tmp := image.NewRGBA(image.Rect(0, 0, tw, th))
	d.Dst = tmp
	d.Src = image.NewUniform(c)
	d.Dot = fixed.P(2, face.Metrics().Ascent.Ceil()+1)
	d.DrawString(text)

	const angle = -40.0 * math.Pi / 180.0
	cosA := math.Cos(-angle)
	sinA := math.Sin(-angle)

	// Origin of text box is its right-middle edge anchored at (anchorX, anchorY).
	srcOX := float64(tw - 2)
	srcOY := float64(th) / 2.0

	b := img.Bounds()
	// Bounding box of rotated rectangle in destination space.
	maxExtent := int(math.Ceil(math.Hypot(float64(tw), float64(th)))) + 2
	for dy := -maxExtent; dy <= maxExtent; dy++ {
		for dx := -maxExtent; dx <= maxExtent; dx++ {
			dstX := anchorX + dx
			dstY := anchorY + dy
			if !(image.Point{X: dstX, Y: dstY}).In(b) {
				continue
			}
			// Inverse rotate back into tmp.
			fx := float64(dx)*cosA - float64(dy)*sinA + srcOX
			fy := float64(dx)*sinA + float64(dy)*cosA + srcOY
			ix := int(math.Round(fx))
			iy := int(math.Round(fy))
			if ix >= 0 && ix < tw && iy >= 0 && iy < th {
				sc := tmp.RGBAAt(ix, iy)
				if sc.A == 0 {
					continue
				}
				dc := img.RGBAAt(dstX, dstY)
				alpha := float64(sc.A) / 255.0
				inv := 1.0 - alpha
				img.SetRGBA(dstX, dstY, color.RGBA{
					R: uint8(float64(sc.R)*alpha + float64(dc.R)*inv),
					G: uint8(float64(sc.G)*alpha + float64(dc.G)*inv),
					B: uint8(float64(sc.B)*alpha + float64(dc.B)*inv),
					A: 255,
				})
			}
		}
	}
}

func newChartCanvas(title string) (*image.RGBA, font.Face, font.Face, font.Face, error) {
	titleFace, err := makeFace(18)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	labelFace, err := makeFace(12)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	valueFace, err := makeFace(11)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	img := image.NewRGBA(image.Rect(0, 0, chartWidth, chartHeight))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: colorWhite}, image.Point{}, draw.Src)

	drawTextCentered(img, titleFace, title, chartWidth/2, 28, colorTitle)

	plotBottom := chartHeight - chartMarginBottom
	drawLine(img, chartMarginLeft, chartMarginTop, chartMarginLeft, plotBottom, colorAxis, 1)
	drawLine(img, chartMarginLeft, plotBottom, chartWidth-chartMarginRight, plotBottom, colorAxis, 1)

	return img, titleFace, labelFace, valueFace, nil
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// RenderBarChartPNG renders a bar chart directly to PNG bytes using pure Go
// and the embedded Go Regular TrueType font (no fontconfig/pango/CGO needed).
func RenderBarChartPNG(title string, buckets []SpendBucket) ([]byte, error) {
	img, titleFace, labelFace, valueFace, err := newChartCanvas(title)
	if err != nil {
		return nil, err
	}
	defer func() { _ = titleFace.Close() }()
	defer func() { _ = labelFace.Close() }()
	defer func() { _ = valueFace.Close() }()

	plotWidth := float64(chartWidth - chartMarginLeft - chartMarginRight)
	plotHeight := float64(chartHeight - chartMarginTop - chartMarginBottom)
	maxVal := 1.0
	for _, b := range buckets {
		if b.Total > maxVal {
			maxVal = b.Total
		}
	}

	const gap = 8.0
	barWidth := plotWidth
	if len(buckets) > 0 {
		barWidth = math.Max(4, plotWidth/float64(len(buckets))-gap)
	}

	for i, b := range buckets {
		bh := (b.Total / maxVal) * plotHeight
		x := float64(chartMarginLeft) + float64(i)*(barWidth+gap)
		y := float64(chartMarginTop) + (plotHeight - bh)
		drawRect(img, int(math.Round(x)), int(math.Round(y)), int(math.Round(barWidth)), int(math.Round(bh)), colorBlue)

		centerX := int(math.Round(x + barWidth/2))
		labelY := chartMarginTop + int(plotHeight) + 16
		drawTextRotated(img, labelFace, truncateChartLabel(b.Label), centerX, labelY, colorLabel)
		drawTextCentered(img, valueFace, formatMoney(b.Total), centerX, int(math.Round(y))-6, colorLabel)
	}

	return encodePNG(img)
}

// RenderLineChartPNG renders a chronological spend-over-time line chart to PNG
// bytes using pure Go and the embedded Go Regular TrueType font.
func RenderLineChartPNG(title string, buckets []SpendBucket) ([]byte, error) {
	img, titleFace, labelFace, valueFace, err := newChartCanvas(title)
	if err != nil {
		return nil, err
	}
	defer func() { _ = titleFace.Close() }()
	defer func() { _ = labelFace.Close() }()
	defer func() { _ = valueFace.Close() }()

	plotWidth := float64(chartWidth - chartMarginLeft - chartMarginRight)
	plotHeight := float64(chartHeight - chartMarginTop - chartMarginBottom)
	maxVal := 1.0
	for _, b := range buckets {
		if b.Total > maxVal {
			maxVal = b.Total
		}
	}

	stepX := 0.0
	if len(buckets) > 1 {
		stepX = plotWidth / float64(len(buckets)-1)
	}

	type pt struct {
		x, y  int
		label string
	}
	pts := make([]pt, len(buckets))
	for i, b := range buckets {
		x := int(math.Round(float64(chartMarginLeft) + float64(i)*stepX))
		y := int(math.Round(float64(chartMarginTop) + (plotHeight - (b.Total/maxVal)*plotHeight)))
		pts[i] = pt{x: x, y: y, label: b.Label}
	}

	for i := 1; i < len(pts); i++ {
		drawLine(img, pts[i-1].x, pts[i-1].y, pts[i].x, pts[i].y, colorBlue, 2)
	}
	labelY := chartMarginTop + int(plotHeight) + 16
	for _, p := range pts {
		drawCircle(img, p.x, p.y, 3, colorBlue)
		drawTextRotated(img, valueFace, p.label, p.x, labelY, colorLabel)
	}

	return encodePNG(img)
}
