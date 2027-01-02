package v1

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

// HandleUsageEntriesGet godoc
//
//	@Summary	Get Item Usage History
//	@Tags		Item Usage
//	@Produce	json
//	@Param		id	path	string	true	"Item ID"
//	@Success	200	{array}	repo.UsageEntry
//	@Router		/v1/entities/{id}/usage [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUsageEntriesGet() errchain.HandlerFunc {
	fn := func(r *http.Request, itemID uuid.UUID) ([]repo.UsageEntry, error) {
		auth := services.NewContext(r.Context())
		return ctrl.repo.Usage.GetByItemID(auth, auth.GID, itemID)
	}

	return adapters.CommandID("id", fn, http.StatusOK)
}

// HandleUsageEntryCreate godoc
//
//	@Summary		Mark Item as Used
//	@Description	Records a usage event for the item at the current time
//	@Tags			Item Usage
//	@Produce		json
//	@Param			id	path		string	true	"Item ID"
//	@Success		201	{object}	repo.UsageEntry
//	@Router			/v1/entities/{id}/usage [POST]
//	@Security		Bearer
func (ctrl *V1Controller) HandleUsageEntryCreate() errchain.HandlerFunc {
	fn := func(r *http.Request, itemID uuid.UUID) (repo.UsageEntry, error) {
		auth := services.NewContext(r.Context())
		return ctrl.repo.Usage.Create(auth, auth.GID, itemID)
	}

	return adapters.CommandID("id", fn, http.StatusCreated)
}

// HandleUsageEntryDelete godoc
//
//	@Summary	Delete Usage Entry
//	@Tags		Item Usage
//	@Produce	json
//	@Param		id	path	string	true	"Usage Entry ID"
//	@Success	204
//	@Router		/v1/usage/{id} [DELETE]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUsageEntryDelete() errchain.HandlerFunc {
	fn := func(r *http.Request, entryID uuid.UUID) (any, error) {
		auth := services.NewContext(r.Context())
		err := ctrl.repo.Usage.Delete(auth, auth.GID, entryID)
		return nil, err
	}

	return adapters.CommandID("id", fn, http.StatusNoContent)
}
