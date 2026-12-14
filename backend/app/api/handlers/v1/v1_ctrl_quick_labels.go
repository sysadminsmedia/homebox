package v1

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/hay-kot/httpkit/server"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
	"github.com/sysadminsmedia/homebox/backend/pkgs/labelmaker"
)

type (
	// QuickLabelRequest renders QR labels for items and locations.
	QuickLabelRequest struct {
		EntityIDs []uuid.UUID `json:"entityIds" validate:"required,min=1,max=500"`
		// Preset is a tape key from /labels/quick/presets; it supplies height
		// and margin unless they are given explicitly.
		Preset string `json:"preset"`
		// Height is the tape width / label height in mm.
		Height float64 `json:"height" validate:"gte=0,lte=200"`
		// Width is the label length in mm; 0 sizes each label to its content.
		Width float64 `json:"width" validate:"gte=0,lte=500"`
		// Margin in mm; negative uses the preset's margin.
		Margin *float64 `json:"margin,omitempty" extensions:"x-nullable"`
		// QRSize is the QR edge length in mm; 0 fills the printable height.
		QRSize float64 `json:"qrSize" validate:"gte=0,lte=200"`
		// ErrorCorrection is L, M, Q or H.
		ErrorCorrection string  `json:"errorCorrection" validate:"omitempty,oneof=L M Q H"`
		QuietZone       int     `json:"quietZone"       validate:"gte=0,lte=4"`
		ShowName        bool    `json:"showName"`
		ShowAssetID     bool    `json:"showAssetId"`
		FontSize        float64 `json:"fontSize"  validate:"gte=0,lte=72"`
		MaxLength       float64 `json:"maxLength" validate:"gte=0,lte=500"`
		// Compact upper-cases the link so the QR code can use alphanumeric mode.
		Compact bool `json:"compact"`
		// BaseURL overrides the collection's QR base URL for this request.
		BaseURL string `json:"baseUrl" validate:"omitempty,max=255"`
		// Format is json (SVG markup for preview and printing), svg, png or pdf.
		Format string `json:"format" validate:"required,oneof=json svg png pdf"`
		DPI    int    `json:"dpi"    validate:"omitempty,min=72,max=1200"`
		Copies int    `json:"copies" validate:"omitempty,min=1,max=50"`
	}

	QuickLabelOut struct {
		EntityID uuid.UUID `json:"entityId"`
		Name     string    `json:"name"`
		AssetID  string    `json:"assetId"`
		URL      string    `json:"url"`
		Width    float64   `json:"width"`
		Height   float64   `json:"height"`
		SVG      string    `json:"svg"`
	}

	QuickLabelPreviewOut struct {
		BaseURL string          `json:"baseUrl"`
		Labels  []QuickLabelOut `json:"labels"`
	}
)

// quickLabelBaseURL resolves the base of the encoded links: request override,
// then the collection's setting, then HBOX_LABEL_MAKER_QR_BASE_URL, then the
// instance URL (including its sub-path).
func (ctrl *V1Controller) quickLabelBaseURL(r *http.Request, override string, gid uuid.UUID) string {
	if v := strings.TrimSpace(override); v != "" {
		return v
	}
	if g, err := ctrl.repo.Groups.GroupByID(r.Context(), gid); err == nil && g.LabelBaseURL != "" {
		return g.LabelBaseURL
	}
	if v := ctrl.config.LabelMaker.QrBaseUrl; v != nil && strings.TrimSpace(*v) != "" {
		return strings.TrimSpace(*v)
	}
	base := strings.TrimRight(GetHBURL(r, &ctrl.config.Options, ctrl.url), "/")
	if sub := strings.TrimRight(ctrl.config.Web.AppBase, "/"); sub != "" && !strings.HasSuffix(base, sub) {
		base += sub
	}
	return base
}

// HandleQuickLabelPresets godoc
//
//	@Summary	Quick label tape presets
//	@Tags		Labels
//	@Produce	json
//	@Success	200	{object}	[]labelmaker.QuickLabelPreset
//	@Router		/v1/labels/quick/presets [Get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleQuickLabelPresets() errchain.HandlerFunc {
	fn := func(r *http.Request) ([]labelmaker.QuickLabelPreset, error) {
		return labelmaker.QuickLabelPresets, nil
	}
	return adapters.Command(fn, http.StatusOK)
}

var unsafeFilename = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func quickLabelFilename(l QuickLabelOut, ext string) string {
	base := l.AssetID
	if base == "" {
		base = l.EntityID.String()[:8]
	}
	name := strings.Trim(unsafeFilename.ReplaceAllString(l.Name, "-"), "-")
	if len(name) > 40 {
		name = name[:40]
	}
	if name != "" {
		base += "_" + name
	}
	return "label_" + base + "." + ext
}

// HandleQuickLabelRender godoc
//
//	@Summary	Render quick QR labels
//	@Description	Renders one QR label per entity (items or locations of the current
//	@Description	collection). format=json returns SVG markup for preview and browser
//	@Description	printing; svg and png return a file for one label and a ZIP for several;
//	@Description	pdf returns one page per label, sized to the label.
//	@Tags		Labels
//	@Accept		json
//	@Produce	json,image/svg+xml,image/png,application/pdf,application/zip
//	@Param		payload	body		QuickLabelRequest	true	"Label options"
//	@Success	200		{object}	QuickLabelPreviewOut
//	@Router		/v1/labels/quick [Post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleQuickLabelRender() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		auth := services.NewContext(r.Context())
		req, err := adapters.DecodeBody[QuickLabelRequest](r)
		if err != nil {
			return err
		}

		opts := labelmaker.QuickLabelOptions{
			Height:          req.Height,
			Width:           req.Width,
			QRSize:          req.QRSize,
			ErrorCorrection: req.ErrorCorrection,
			QuietZone:       req.QuietZone,
			ShowName:        req.ShowName,
			ShowID:          req.ShowAssetID,
			FontSize:        req.FontSize,
			MaxLength:       req.MaxLength,
		}
		if req.Preset != "" {
			p := labelmaker.GetQuickLabelPreset(req.Preset)
			if p == nil {
				return validate.NewRequestError(fmt.Errorf("unknown preset %q", req.Preset), http.StatusBadRequest)
			}
			if opts.Height == 0 {
				opts.Height = p.TapeWidth
			}
			opts.Margin = p.Margin
			if opts.Width == 0 {
				opts.Width = p.Length
			}
		}
		if req.Margin != nil && *req.Margin >= 0 {
			opts.Margin = *req.Margin
		}
		if err := opts.Normalize(); err != nil {
			return validate.NewRequestError(err, http.StatusBadRequest)
		}

		base := ctrl.quickLabelBaseURL(r, req.BaseURL, auth.GID)
		if _, err := labelmaker.QuickLabelURL(base, 1, "", false); err != nil {
			return validate.NewRequestError(err, http.StatusBadRequest)
		}

		copies := max(req.Copies, 1)
		if len(req.EntityIDs)*copies > 1000 {
			return validate.NewRequestError(errors.New("at most 1000 labels per request"), http.StatusBadRequest)
		}

		var (
			outs    []QuickLabelOut
			layouts []*labelmaker.QuickLabelLayout
		)
		for _, id := range req.EntityIDs {
			// Group-scoped lookup: entities of other collections are not found.
			e, err := ctrl.repo.Entities.GetOneByGroup(auth, auth.GID, id)
			if err != nil {
				if ent.IsNotFound(err) {
					return validate.NewRequestError(fmt.Errorf("entity %s not found", id), http.StatusNotFound)
				}
				return err
			}
			path := "/item/" + e.ID.String()
			if e.EntityType != nil && e.EntityType.IsLocation {
				path = "/location/" + e.ID.String()
			}
			link, err := labelmaker.QuickLabelURL(base, int64(e.AssetID), path, req.Compact)
			if err != nil {
				return validate.NewRequestError(err, http.StatusBadRequest)
			}
			lay, err := labelmaker.LayoutQuickLabel(opts, labelmaker.QuickLabelData{
				Name:    e.Name,
				AssetID: e.AssetID.String(),
				URL:     link,
			})
			if err != nil {
				return validate.NewRequestError(err, http.StatusBadRequest)
			}
			out := QuickLabelOut{
				EntityID: e.ID,
				Name:     e.Name,
				AssetID:  e.AssetID.String(),
				URL:      link,
				Width:    lay.Width,
				Height:   lay.Height,
			}
			for range copies {
				outs = append(outs, out)
				layouts = append(layouts, lay)
			}
		}

		dpi := req.DPI
		if dpi == 0 {
			dpi = 300
		}

		switch req.Format {
		case "json":
			for i := range outs {
				outs[i].SVG = string(layouts[i].SVG())
			}
			return server.JSON(w, http.StatusOK, QuickLabelPreviewOut{BaseURL: base, Labels: outs})

		case "pdf":
			data, err := labelmaker.QuickLabelsPDF(layouts)
			if err != nil {
				return err
			}
			return writeFile(w, "application/pdf", "labels.pdf", data)

		default: // svg, png
			render := func(l *labelmaker.QuickLabelLayout) ([]byte, error) {
				if req.Format == "svg" {
					return l.SVG(), nil
				}
				return l.PNG(dpi)
			}
			mime := map[string]string{"svg": "image/svg+xml", "png": "image/png"}[req.Format]
			if len(layouts) == 1 {
				data, err := render(layouts[0])
				if err != nil {
					return validate.NewRequestError(err, http.StatusBadRequest)
				}
				return writeFile(w, mime, quickLabelFilename(outs[0], req.Format), data)
			}
			var buf bytes.Buffer
			zw := zip.NewWriter(&buf)
			seen := map[string]int{}
			for i, l := range layouts {
				data, err := render(l)
				if err != nil {
					return validate.NewRequestError(err, http.StatusBadRequest)
				}
				name := quickLabelFilename(outs[i], req.Format)
				if n := seen[name]; n > 0 {
					name = strings.TrimSuffix(name, "."+req.Format) + fmt.Sprintf("_%d.", n+1) + req.Format
				}
				seen[quickLabelFilename(outs[i], req.Format)]++
				f, err := zw.Create(name)
				if err != nil {
					return err
				}
				if _, err := f.Write(data); err != nil {
					return err
				}
			}
			if err := zw.Close(); err != nil {
				return err
			}
			return writeFile(w, "application/zip", "labels.zip", buf.Bytes())
		}
	}
}

func writeFile(w http.ResponseWriter, mime, filename string, data []byte) error {
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if mime == "image/svg+xml" {
		// Rendered markup only; never let it run as a document.
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	}
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(data)
	return err
}
