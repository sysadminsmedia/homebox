package tools

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestNotifierToolsDenyWorkloadIdentities(t *testing.T) {
	ctx := workloadIdentityContext()

	for _, tool := range notifierTools(&Env{}) {
		t.Run(tool.Name, func(t *testing.T) {
			_, err := tool.Handler(ctx, nil)
			require.ErrorIs(t, err, errWorkloadDenied)
		})
	}
}

func TestUserToolsDenyWorkloadIdentities(t *testing.T) {
	ctx := workloadIdentityContext()

	for _, tool := range userTools(&Env{}) {
		t.Run(tool.Name, func(t *testing.T) {
			_, err := tool.Handler(ctx, nil)
			require.ErrorIs(t, err, errWorkloadDenied)
		})
	}
}

func workloadIdentityContext() context.Context {
	uid := uuid.New()
	gid := uuid.New()
	ctx := services.SetUserCtx(context.Background(), &repo.UserOut{
		ID:             uid,
		DefaultGroupID: gid,
		GroupIDs:       []uuid.UUID{gid},
	}, "workload-token")
	ctx = services.SetTenantCtx(ctx, gid)
	return services.SetWorkloadIdentityAuth(ctx, uuid.New())
}
