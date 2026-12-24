package v1

import (
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/hay-kot/httpkit/server"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

// HandleValueReport godoc
//
//	@Summary		Get Value Report
//	@Description	Items that are neither archived nor sold with their estimated values, the location and tag trees, and the valuation history.
//	@Tags			Value
//	@Produce		json
//	@Success		200	{object}	repo.ValueReport
//	@Router			/v1/value [GET]
//	@Security		Bearer
func (ctrl *V1Controller) HandleValueReport() errchain.HandlerFunc {
	fn := func(r *http.Request) (repo.ValueReport, error) {
		auth := services.NewContext(r.Context())
		return ctrl.repo.Value.Report(auth, auth.GID)
	}

	return adapters.Command(fn, http.StatusOK)
}

// HandleValueHistoryImport godoc
//
//	@Summary		Import Valuation History Point
//	@Description	Writes the history point for a date, replacing any already there.
//	@Tags			Value
//	@Accept			json
//	@Param			payload	body	repo.ValueSnapshotImport	true	"History point"
//	@Success		204
//	@Router			/v1/value/history [POST]
//	@Security		Bearer
func (ctrl *V1Controller) HandleValueHistoryImport() errchain.HandlerFunc {
	fn := func(r *http.Request, body repo.ValueSnapshotImport) (any, error) {
		// A day's grace, for clients ahead of UTC.
		if body.Date > time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly) {
			return nil, validate.NewFieldErrors(validate.NewFieldError("date", "must not be in the future"))
		}
		auth := services.NewContext(r.Context())
		return nil, ctrl.repo.Value.ImportSnapshot(auth, auth.GID, repo.ValueSnapshot{
			Date: body.Date, Total: *body.Total, Household: body.Household, ItemCount: *body.ItemCount,
		})
	}

	return adapters.Action(fn, http.StatusNoContent)
}

// HandleValueHistoryDelete godoc
//
//	@Summary		Delete Valuation History Point
//	@Description	Removes the history point for a date.
//	@Tags			Value
//	@Param			date	path	string	true	"Date (YYYY-MM-DD)"
//	@Success		204
//	@Router			/v1/value/history/{date} [DELETE]
//	@Security		Bearer
func (ctrl *V1Controller) HandleValueHistoryDelete() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		auth := services.NewContext(r.Context())
		found, err := ctrl.repo.Value.DeleteSnapshot(auth, auth.GID, chi.URLParam(r, "date"))
		if err != nil {
			return err
		}
		if !found {
			return validate.NewRequestError(errors.New("no history point on that date"), http.StatusNotFound)
		}
		return server.JSON(w, http.StatusNoContent, nil)
	}
}
