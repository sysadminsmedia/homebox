package v1

import (
	"net/http"

	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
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
//	@Param			payload	body	repo.ValueSnapshot	true	"History point"
//	@Success		204
//	@Router			/v1/value/history [POST]
//	@Security		Bearer
func (ctrl *V1Controller) HandleValueHistoryImport() errchain.HandlerFunc {
	fn := func(r *http.Request, body repo.ValueSnapshot) (any, error) {
		auth := services.NewContext(r.Context())
		return nil, ctrl.repo.Value.ImportSnapshot(auth, auth.GID, body)
	}

	return adapters.Action(fn, http.StatusNoContent)
}
