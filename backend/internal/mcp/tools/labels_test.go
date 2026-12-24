package tools

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLabelBaseURL(t *testing.T) {
	ctx := WithOrigin(context.Background(), "https://inv.example")
	assert.Equal(t, "https://inv.example", labelBaseURL(ctx, Config{AppBase: "/"}))
	assert.Equal(t, "https://inv.example/homebox", labelBaseURL(ctx, Config{AppBase: "/homebox/"}))
	assert.Equal(t, "https://public.example/homebox", labelBaseURL(ctx, Config{WebURL: "https://public.example", AppBase: "/homebox/"}))
}
