package labelmaker

import (
	"bytes"
	"fmt"
	"image/png"
	"math"
	"strings"

	"codeberg.org/go-pdf/fpdf"
	"github.com/rs/zerolog/log"
)

// Auto length is for continuous tape: the label is as long as its content
// needs, with the template width as the minimum. It is a template setting kept
// in canvasData so it needs no schema change.
const autoLengthKey = "autoLength"

// maxAutoLengthMM bounds how much tape one label can use.
const maxAutoLengthMM = 1000.0

// IsAutoLength reports whether a template's width follows its content.
func IsAutoLength(canvasData map[string]interface{}) bool {
	enabled, _ := canvasData[autoLengthKey].(bool)
	return enabled
}

// autoLengthWidth returns the width in pixels for an auto-length label: the
// rightmost content edge plus a margin equal to the leftmost element's offset,
// and never less than minWidth.
func (r *TemplateRenderer) autoLengthWidth(canvasData map[string]interface{}, entity *EntityData, dpi, minWidth int) (int, error) {
	objects, _ := canvasData["objects"].([]interface{})

	left, right := math.Inf(1), 0.0
	for _, obj := range objects {
		objMap, ok := obj.(map[string]interface{})
		if !ok {
			continue
		}
		elem := parseCanvasElement(objMap)
		elem.unbounded = true

		w, h, ok := r.elementExtent(elem, entity, dpi)
		if !ok {
			continue
		}
		minX, maxX := horizontalSpan(float64(scaleCoord(elem.Left, dpi)), w, h, elem.Angle)
		left = min(left, minX)
		right = max(right, maxX)
	}

	width := float64(minWidth)
	if right > 0 {
		width = max(width, math.Ceil(right+max(left, 0)))
	}
	if width > float64(mmToPixels(maxAutoLengthMM, dpi)) {
		return 0, fmt.Errorf("label would be longer than %g mm", maxAutoLengthMM)
	}
	return int(width), nil
}

// elementExtent is the unrotated size, in render pixels, of what an element
// draws. ok is false when it draws nothing.
func (r *TemplateRenderer) elementExtent(elem CanvasElement, entity *EntityData, dpi int) (w, h float64, ok bool) {
	dataType, _ := elem.Data["type"].(string)
	elemType := strings.ToLower(elem.Type)
	box := func() (float64, float64, bool) {
		return float64(scaleCoord(elem.Width*elem.ScaleX, dpi)),
			float64(scaleCoord(elem.Height*elem.ScaleY, dpi)), true
	}
	text := func(s string) (float64, float64, bool) {
		if s == "" {
			return 0, 0, false
		}
		ctx := r.prepareTextRender(elem, s, dpi)
		width := ctx.textWidth
		if ctx.textAlign != "left" {
			width = max(width, ctx.scaledContainerWidth)
		}
		return float64(width), float64(ctx.textHeight), true
	}

	switch {
	case dataType == "barcode":
		source, _ := elem.Data["contentSource"].(string)
		if r.getBarcodeContent(source, entity) == "" {
			return 0, 0, false
		}
		return box()
	case dataType == "data_field":
		field, _ := elem.Data["field"].(string)
		return text(r.getFieldValue(field, entity))
	}

	switch elemType {
	case "itext", "i-text", "text", "textbox":
		return text(r.resolveTextContent(elem.Text, entity))
	case "rect", "image":
		return box()
	case "line":
		return float64(scaleCoord(max(elem.X1, elem.X2), dpi)), 0, true
	}
	return 0, 0, false
}

// horizontalSpan is the range of x covered by a w x h box whose top-left corner
// is at left, turned clockwise about that corner.
func horizontalSpan(left, w, h, angle float64) (minX, maxX float64) {
	sin, cos := math.Sincos(angle * math.Pi / 180)
	minX, maxX = left, left
	for _, corner := range [][2]float64{{w, 0}, {0, h}, {w, h}} {
		x := left + corner[0]*cos - corner[1]*sin
		minX, maxX = min(minX, x), max(maxX, x)
	}
	return minX, maxX
}

// renderTapePDF puts each auto-length label on a page of its own size, since
// their lengths differ and a grid would overlap them.
func (r *TemplateRenderer) renderTapePDF(template *TemplateData, items []*EntityData) ([]byte, error) {
	dpi := template.DPI
	if dpi <= 0 {
		dpi = 300
	}

	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(0, 0, 0)
	pdf.SetAutoPageBreak(false, 0)

	pages := 0
	for i, item := range items {
		if item == nil {
			continue
		}
		data, err := r.RenderTemplate(RenderContext{Entity: item, Template: template})
		if err != nil {
			log.Warn().Err(err).Int("index", i).Msg("failed to render label template, skipping")
			continue
		}
		size, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("failed to read rendered label: %w", err)
		}

		width := float64(size.Width) * 25.4 / float64(dpi)
		pdf.AddPageFormat("P", fpdf.SizeType{Wd: width, Ht: template.Height})
		name := fmt.Sprintf("label_%d", i)
		options := fpdf.ImageOptions{ImageType: "PNG"}
		pdf.RegisterImageOptionsReader(name, options, bytes.NewReader(data))
		pdf.ImageOptions(name, 0, 0, width, template.Height, false, options, 0, "")
		pages++
	}
	if pages == 0 {
		return nil, fmt.Errorf("no labels could be rendered")
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, fmt.Errorf("failed to generate PDF: %w", err)
	}
	return buf.Bytes(), nil
}
