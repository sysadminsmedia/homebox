package helpers

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"codeberg.org/go-pdf/fpdf"
	qrcode "github.com/skip2/go-qrcode"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

const (
	mmPerPt = 25.4 / 72.0

	a4WidthMM  = 210.0
	a4HeightMM = 297.0

	marginLeftMM        = 5.0
	marginRightMM       = 5.0
	firstQRTopMM        = 15.0
	marginBottomMM      = 10.0
	rowPitchMM          = 40.0
	qrSideMM            = 30.5
	emojiSideMM         = 3.8
	emojiGapMM          = 1.0
	footerFontSize      = 8.0
	textBaselineBelowPt = 9.921
	emojiBottomBelowPt  = 12.291
	captionBelowPt      = 21.5
	captionDescentPt    = 2.0
	captionFont         = "caption"
)

// LabelEntry describes a single QR label on a generated PDF sheet.
type LabelEntry struct {
	URL     string
	Caption string
	Kind    string // "item", "location", or "url"
}

// URLLabelEntries builds label entries directly from caller-supplied URLs.
func URLLabelEntries(urls []string) []LabelEntry {
	var out []LabelEntry
	for _, raw := range urls {
		u := strings.TrimSpace(raw)
		if u == "" {
			continue
		}
		kind := "url"
		if strings.Contains(u, "/location/") {
			kind = "location"
		} else if strings.Contains(u, "/item/") {
			kind = "item"
		}
		out = append(out, LabelEntry{URL: u, Caption: u, Kind: kind})
	}
	return out
}

var nonSlugRe = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// LabelSheetFilename returns "<slug>-qr.pdf" for a single item/location label,
// or "qr-sheet.pdf" otherwise.
func LabelSheetFilename(entries []LabelEntry) string {
	if len(entries) == 1 && entries[0].Kind != "url" {
		t := transform.Chain(norm.NFKD, runes.Remove(runes.In(unicode.Mn)))
		normCap, _, err := transform.String(t, entries[0].Caption)
		if err != nil {
			normCap = entries[0].Caption
		}
		slug := nonSlugRe.ReplaceAllString(normCap, "-")
		slug = strings.Trim(slug, "-")
		if len(slug) > 60 {
			slug = strings.TrimRight(slug[:60], "-")
		}
		if slug != "" {
			return slug + "-qr.pdf"
		}
	}
	return "qr-sheet.pdf"
}

func truncateToWidthMM(pdf *fpdf.Fpdf, text string, maxWidthMM float64) string {
	if pdf.GetStringWidth(text) <= maxWidthMM {
		return text
	}
	r := []rune(text)
	for len(r) > 1 && pdf.GetStringWidth(string(r)+"...") > maxWidthMM {
		r = r[:len(r)-1]
	}
	return string(r) + "..."
}

// printableText replaces runes the caption font cannot draw, which would
// otherwise render as blanks or corrupt the PDF text stream.
func printableText(font *sfnt.Font, text string) string {
	var buf sfnt.Buffer
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if r > 0xFFFF {
			return '?'
		}
		if glyph, err := font.GlyphIndex(&buf, r); err != nil || glyph == 0 {
			return '?'
		}
		return r
	}, norm.NFC.String(text))
}

// GenerateLabelSheetPDF renders a printable A4 PDF of QR code labels using
// pure Go (go-qrcode + codeberg.org/go-pdf/fpdf).
func GenerateLabelSheetPDF(entries []LabelEntry, cols int, brandingText string) ([]byte, error) {
	if len(entries) == 0 {
		return nil, fmt.Errorf("no label entries to render -- resolve at least one item, location, or URL first")
	}
	if cols <= 0 {
		cols = 5
	}
	if cols > 10 {
		cols = 10
	}

	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetAutoPageBreak(false, 0)
	// An embedded Unicode font, as the built-in PDF fonts garble non-ASCII text.
	captionGlyphs, err := sfnt.Parse(goregular.TTF)
	if err != nil {
		return nil, fmt.Errorf("parse caption font: %w", err)
	}
	pdf.AddUTF8FontFromBytes(captionFont, "", slices.Clone(goregular.TTF))
	pdf.SetTextColor(0, 0, 0)

	emojiBytes, err := base64.StdEncoding.DecodeString(LabelEmojiPNGBase64)
	if err != nil {
		return nil, fmt.Errorf("decode label emoji: %w", err)
	}
	pdf.RegisterImageOptionsReader("emoji", fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(emojiBytes))

	cellWidth := (a4WidthMM - marginLeftMM - marginRightMM) / float64(cols)
	qrSide := math.Min(qrSideMM, cellWidth-2.0)
	footerDepthMM := (captionBelowPt + captionDescentPt) * mmPerPt
	usableHeight := a4HeightMM - firstQRTopMM - marginBottomMM - qrSideMM - footerDepthMM
	rows := int(math.Floor(usableHeight/rowPitchMM)) + 1
	if rows < 1 {
		rows = 1
	}
	perPage := cols * rows
	maxTextWidth := cellWidth - emojiSideMM - emojiGapMM - 2.0
	branding := strings.TrimSpace(brandingText)

	qrCache := make(map[string]string)

	pdf.AddPage()
	for i, entry := range entries {
		indexOnPage := i % perPage
		if i > 0 && indexOnPage == 0 {
			pdf.AddPage()
		}
		row := indexOnPage / cols
		col := indexOnPage % cols
		centerX := marginLeftMM + float64(col)*cellWidth + cellWidth/2.0
		qrTop := firstQRTopMM + float64(row)*rowPitchMM
		qrBottom := qrTop + qrSide

		imgName, ok := qrCache[entry.URL]
		if !ok {
			q, err := qrcode.New(entry.URL, qrcode.Medium)
			if err != nil {
				return nil, fmt.Errorf("generate QR code for %q: %w", entry.URL, err)
			}
			q.DisableBorder = true
			pngBytes, err := encodeQRWithQuietZone(q, 2, 400)
			if err != nil {
				return nil, fmt.Errorf("encode QR code PNG for %q: %w", entry.URL, err)
			}
			imgName = fmt.Sprintf("qr-%d", len(qrCache))
			pdf.RegisterImageOptionsReader(imgName, fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(pngBytes))
			qrCache[entry.URL] = imgName
		}

		pdf.ImageOptions(imgName, centerX-qrSide/2.0, qrTop, qrSide, qrSide, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")

		footer := ""
		textWidth := 0.0
		pdf.SetFont("Helvetica", "", footerFontSize)
		if branding != "" {
			footer = truncateToWidthMM(pdf, branding, maxTextWidth)
			textWidth = pdf.GetStringWidth(footer)
		}
		groupWidth := emojiSideMM
		if footer != "" {
			groupWidth += emojiGapMM + textWidth
		}
		startX := centerX - groupWidth/2.0

		emojiTop := qrBottom + emojiBottomBelowPt*mmPerPt - emojiSideMM
		pdf.ImageOptions("emoji", startX, emojiTop, emojiSideMM, emojiSideMM, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")

		if footer != "" {
			baselineY := qrBottom + textBaselineBelowPt*mmPerPt
			pdf.Text(startX+emojiSideMM+emojiGapMM, baselineY, footer)
		}

		if entry.Caption != "" {
			pdf.SetFont(captionFont, "", footerFontSize)
			caption := truncateToWidthMM(pdf, printableText(captionGlyphs, entry.Caption), cellWidth-2.0)
			pdf.Text(centerX-pdf.GetStringWidth(caption)/2.0, qrBottom+captionBelowPt*mmPerPt, caption)
		}
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func newGrayWhite(side int) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, side, side))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	return img
}

func encodeQRWithQuietZone(q *qrcode.QRCode, quietZoneModules, targetSize int) ([]byte, error) {
	bitmap := q.Bitmap()
	n := len(bitmap)
	total := n + 2*quietZoneModules
	scale := targetSize / total
	if scale < 1 {
		scale = 1
	}
	side := total * scale

	img := newGrayWhite(side)
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			if !bitmap[r][c] {
				continue
			}
			y0 := (r + quietZoneModules) * scale
			x0 := (c + quietZoneModules) * scale
			for y := y0; y < y0+scale; y++ {
				for x := x0; x < x0+scale; x++ {
					img.Pix[y*img.Stride+x] = 0
				}
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
