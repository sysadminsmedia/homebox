package v1

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

func TestLayoutRequestError(t *testing.T) {
	status := func(err error) int {
		var re *validate.RequestError
		if errors.As(err, &re) {
			return re.Status
		}
		return 0
	}

	cases := map[string]struct {
		err  error
		want int
	}{
		"not found":          {repo.ErrLayoutNotFound, http.StatusNotFound},
		"entity not found":   {fmt.Errorf("%w: x", repo.ErrEntityNotFound), http.StatusNotFound},
		"already a layout":   {repo.ErrLayoutExists, http.StatusConflict},
		"not a location":     {repo.ErrNotALocation, http.StatusUnprocessableEntity},
		"outside the layout": {fmt.Errorf("%w: x", repo.ErrNotOnThisLayout), http.StatusUnprocessableEntity},
		"bad placement":      {repo.ErrBadPlacement, http.StatusUnprocessableEntity},
		"foreign picture":    {repo.ErrPictureNotOwned, http.StatusUnprocessableEntity},
		"foreign drawing":    {repo.ErrDrawingNotOwned, http.StatusUnprocessableEntity},
		"anything else":      {errors.New("database is down"), 0},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := layoutRequestError(c.err)
			require.Error(t, got)
			assert.Equal(t, c.want, status(got))
		})
	}

	require.NoError(t, layoutRequestError(nil))
}
