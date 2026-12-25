package v1

import (
	"net/http"

	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

// HandleSearchIndexProgress returns the current collection's embedding progress.
//
//	@Summary	Get search embedding index progress
//	@Tags		Statistics
//	@Produce	json
//	@Success	200	{object}	search.IndexProgress
//	@Router		/v1/groups/statistics/search-index [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleSearchIndexProgress() errchain.HandlerFunc {
	fn := func(r *http.Request) (search.IndexProgress, error) {
		auth := services.NewContext(r.Context())
		return ctrl.repo.Entities.SearchIndexProgress(auth, auth.GID)
	}
	return adapters.Command(fn, http.StatusOK)
}
