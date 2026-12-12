package v1

import (
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

// layoutRequestError gives a layout error the status the caller should see. Errors
// that are not about the request pass through, and become a 500.
func layoutRequestError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, repo.ErrLayoutNotFound), errors.Is(err, repo.ErrEntityNotFound):
		return validate.NewRequestError(err, http.StatusNotFound)
	case errors.Is(err, repo.ErrLayoutExists):
		return validate.NewRequestError(err, http.StatusConflict)
	case errors.Is(err, repo.ErrNotALocation),
		errors.Is(err, repo.ErrNotOnThisLayout),
		errors.Is(err, repo.ErrBadPlacement),
		errors.Is(err, repo.ErrNotAChild),
		errors.Is(err, repo.ErrPictureNotOwned),
		errors.Is(err, repo.ErrDrawingNotOwned):
		return validate.NewRequestError(err, http.StatusUnprocessableEntity)
	default:
		return err
	}
}

// LayoutCreate makes a location into a layout.
type LayoutCreate struct {
	LocationID uuid.UUID `json:"locationId" validate:"required"`
	Width      float64   `json:"width"`
	Height     float64   `json:"height"`
}

// EntityOrder lists children of one parent in the order they should sit.
type EntityOrder struct {
	IDs []uuid.UUID `json:"ids" validate:"required"`
}

// LayoutDrawingSet sets or clears a layout's floor plan. A null attachmentId clears it.
type LayoutDrawingSet struct {
	AttachmentID *uuid.UUID `json:"attachmentId" extensions:"x-nullable"`
}

// HandleLayoutsGetAll godoc
//
//	@Summary	Get All Layouts
//	@Tags		Layouts
//	@Produce	json
//	@Success	200	{object}	[]repo.LayoutSummary
//	@Router		/v1/layouts [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleLayoutsGetAll() errchain.HandlerFunc {
	fn := func(r *http.Request) ([]repo.LayoutSummary, error) {
		auth := services.NewContext(r.Context())
		return ctrl.repo.Layouts.List(r.Context(), auth.GID)
	}

	return adapters.Command(fn, http.StatusOK)
}

// HandleLayoutGet godoc
//
//	@Summary	Get Layout
//	@Tags		Layouts
//	@Produce	json
//	@Param		id	path		string	true	"Location ID of the layout"
//	@Success	200	{object}	repo.LayoutOut
//	@Router		/v1/layouts/{id} [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleLayoutGet() errchain.HandlerFunc {
	fn := func(r *http.Request, ID uuid.UUID) (repo.LayoutOut, error) {
		auth := services.NewContext(r.Context())
		out, err := ctrl.repo.Layouts.Get(r.Context(), auth.GID, ID)
		return out, layoutRequestError(err)
	}

	return adapters.CommandID("id", fn, http.StatusOK)
}

// HandleLayoutCreate godoc
//
//	@Summary	Make a Location a Layout
//	@Tags		Layouts
//	@Produce	json
//	@Param		payload	body		v1.LayoutCreate	true	"Layout Data"
//	@Success	201		{object}	repo.LayoutOut
//	@Router		/v1/layouts [POST]
//	@Security	Bearer
func (ctrl *V1Controller) HandleLayoutCreate() errchain.HandlerFunc {
	fn := func(r *http.Request, body LayoutCreate) (repo.LayoutOut, error) {
		auth := services.NewContext(r.Context())
		out, err := ctrl.repo.Layouts.Create(r.Context(), auth.GID, body.LocationID, body.Width, body.Height)
		return out, layoutRequestError(err)
	}

	return adapters.Action(fn, http.StatusCreated)
}

// HandleLayoutSaveLayout godoc
//
//	@Summary		Save a Layout
//	@Description	Sets the size, places or moves entities and takes entities off the layout, all or nothing.
//	@Tags			Layouts
//	@Produce		json
//	@Param			id		path		string			true	"Location ID of the layout"
//	@Param			payload	body		repo.LayoutSave	true	"Layout"
//	@Success		200		{object}	repo.LayoutOut
//	@Router			/v1/layouts/{id} [PUT]
//	@Security		Bearer
func (ctrl *V1Controller) HandleLayoutSaveLayout() errchain.HandlerFunc {
	fn := func(r *http.Request, ID uuid.UUID, body repo.LayoutSave) (repo.LayoutOut, error) {
		auth := services.NewContext(r.Context())
		out, err := ctrl.repo.Layouts.SaveLayout(r.Context(), auth.GID, ID, body)
		return out, layoutRequestError(err)
	}

	return adapters.ActionID("id", fn, http.StatusOK)
}

// HandleLayoutSetDrawing godoc
//
//	@Summary	Set a Layout's Floor Plan
//	@Tags		Layouts
//	@Produce	json
//	@Param		id		path		string				true	"Location ID of the layout"
//	@Param		payload	body		v1.LayoutDrawingSet	true	"Attachment of the layout's location, or null"
//	@Success	200		{object}	repo.LayoutOut
//	@Router		/v1/layouts/{id}/drawing [PUT]
//	@Security	Bearer
func (ctrl *V1Controller) HandleLayoutSetDrawing() errchain.HandlerFunc {
	fn := func(r *http.Request, ID uuid.UUID, body LayoutDrawingSet) (repo.LayoutOut, error) {
		auth := services.NewContext(r.Context())
		out, err := ctrl.repo.Layouts.SetDrawing(r.Context(), auth.GID, ID, body.AttachmentID)
		return out, layoutRequestError(err)
	}

	return adapters.ActionID("id", fn, http.StatusOK)
}

// HandleLayoutDelete godoc
//
//	@Summary		Turn a Layout Back Into a Location
//	@Description	The location stays; its placements are removed.
//	@Tags			Layouts
//	@Param			id	path	string	true	"Location ID of the layout"
//	@Success		204
//	@Router			/v1/layouts/{id} [DELETE]
//	@Security		Bearer
func (ctrl *V1Controller) HandleLayoutDelete() errchain.HandlerFunc {
	fn := func(r *http.Request, ID uuid.UUID) (any, error) {
		auth := services.NewContext(r.Context())
		return nil, layoutRequestError(ctrl.repo.Layouts.Delete(r.Context(), auth.GID, ID))
	}

	return adapters.CommandID("id", fn, http.StatusNoContent)
}

// HandleEntitySetOrder godoc
//
//	@Summary		Order the Children of an Entity
//	@Description	Puts the listed direct children in the listed order: shelves in a rack, bins on a shelf.
//	@Tags			Layouts
//	@Param			id		path	string			true	"ID of the parent"
//	@Param			payload	body	v1.EntityOrder	true	"Children, first to last"
//	@Success		204
//	@Router			/v1/entities/{id}/order [PUT]
//	@Security		Bearer
func (ctrl *V1Controller) HandleEntitySetOrder() errchain.HandlerFunc {
	fn := func(r *http.Request, ID uuid.UUID, body EntityOrder) (any, error) {
		auth := services.NewContext(r.Context())
		return nil, layoutRequestError(ctrl.repo.Layouts.SetOrder(r.Context(), auth.GID, ID, body.IDs))
	}

	return adapters.ActionID("id", fn, http.StatusNoContent)
}
