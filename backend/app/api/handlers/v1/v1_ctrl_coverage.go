package v1

import (
	"net/http"

	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

// HandleCoverageReport godoc
//
//	@Summary		Get Coverage Report
//	@Description	Items that are neither archived nor sold, with their value, insurance and warranty fields.
//	@Tags			Coverage
//	@Produce		json
//	@Success		200	{object}	repo.CoverageReport
//	@Router			/v1/coverage [GET]
//	@Security		Bearer
func (ctrl *V1Controller) HandleCoverageReport() errchain.HandlerFunc {
	fn := func(r *http.Request) (repo.CoverageReport, error) {
		auth := services.NewContext(r.Context())
		return ctrl.repo.Entities.Coverage(auth, auth.GID)
	}

	return adapters.Command(fn, http.StatusOK)
}
