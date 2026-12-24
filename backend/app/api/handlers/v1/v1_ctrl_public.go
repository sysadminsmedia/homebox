package v1

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/hay-kot/httpkit/server"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// HandlePublicContact godoc
//
//	@Summary		Public contact details
//	@Description	Contact details to show on the login screen to someone who followed a link to an item. No authentication.
//	@Tags			Base
//	@Produce		json
//	@Param			entity	query		string	false	"Item or location ID from the link"
//	@Param			assetId	query		string	false	"Asset ID from the link"
//	@Success		200		{object}	repo.PublicContact
//	@Router			/v1/public/contact [GET]
func (ctrl *V1Controller) HandlePublicContact() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		// Anyone can sign in to a demo instance and change the text, so it is
		// never shown to the public there.
		if ctrl.isDemo {
			return server.JSON(w, http.StatusOK, repo.PublicContact{})
		}

		// An ID that does not parse is treated as no ID.
		entityID, err := uuid.Parse(r.URL.Query().Get("entity"))
		if err != nil {
			entityID = uuid.Nil
		}
		assetID, ok := repo.ParseAssetID(r.URL.Query().Get("assetId"))
		if !ok {
			assetID = 0
		}

		contact, err := ctrl.repo.Groups.PublicContact(r.Context(), entityID, assetID)
		if err != nil {
			return err
		}

		return server.JSON(w, http.StatusOK, contact)
	}
}
