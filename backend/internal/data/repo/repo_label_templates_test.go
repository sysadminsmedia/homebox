package repo

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The PT-D610BT prints at 180 dpi and takes one image height per tape, so a
// tape template at any other resolution cannot be printed.
func TestLabelTemplatesTapeResolution(t *testing.T) {
	ctx := context.Background()
	tape, die := "brother_tze_12mm", "brother_dk1201"

	create := func(preset *string) LabelTemplateOut {
		out, err := tRepos.LabelTemplates.Create(ctx, tGroup.ID, tUser.ID, LabelTemplateCreate{
			Name: "label", Width: 25, Height: 10.8, DPI: 300, Preset: preset,
		})
		require.NoError(t, err)
		t.Cleanup(func() {
			require.NoError(t, tRepos.LabelTemplates.Delete(ctx, tGroup.ID, tUser.ID, out.ID))
		})
		return out
	}
	update := func(id uuid.UUID, preset *string) LabelTemplateOut {
		out, err := tRepos.LabelTemplates.Update(ctx, tGroup.ID, tUser.ID, LabelTemplateUpdate{
			ID: id, Name: "label", Width: 25, Height: 10.8, DPI: 600, Preset: preset,
		})
		require.NoError(t, err)
		return out
	}

	onTape := create(&tape)
	assert.Equal(t, 180, onTape.DPI)
	assert.Equal(t, 180, update(onTape.ID, &tape).DPI)

	other := create(&die)
	assert.Equal(t, 300, other.DPI)
	assert.Equal(t, 180, update(other.ID, &tape).DPI)
	assert.Equal(t, 600, update(other.ID, nil).DPI)
}
