package repo

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/federatedcredential"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/federatedtoken"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// FederatedCredentialRepository stores workload identity federation trust
// rules and the short-lived tokens exchanged against them.
type FederatedCredentialRepository struct {
	db     *ent.Client
	mapper MapFunc[*ent.FederatedCredential, FederatedCredentialOut]
}

func NewFederatedCredentialRepository(db *ent.Client) *FederatedCredentialRepository {
	return &FederatedCredentialRepository{
		db:     db,
		mapper: mapFederatedCredentialOut,
	}
}

func mapFederatedCredentialOut(c *ent.FederatedCredential) FederatedCredentialOut {
	conditions := c.ClaimConditions
	if conditions == nil {
		conditions = map[string]string{}
	}
	return FederatedCredentialOut{
		ID:              c.ID,
		UserID:          c.UserID,
		Name:            c.Name,
		Issuer:          c.Issuer,
		Subject:         c.Subject,
		Audience:        c.Audience,
		ClaimConditions: conditions,
		CreatedAt:       c.CreatedAt,
		LastUsedAt:      c.LastUsedAt,
	}
}

type (
	// FederatedCredentialCreate describes a trust rule. Subject is matched
	// against the token's "sub" claim; each "*" in it matches any run of
	// characters, e.g. "repo:my-org/my-repo:*".
	FederatedCredentialCreate struct {
		Name     string `json:"name"     validate:"required,min=1,max=255"`
		Issuer   string `json:"issuer"   validate:"required,min=1,max=2048"`
		Subject  string `json:"subject"  validate:"required,min=1,max=1024"`
		Audience string `json:"audience" validate:"required,min=1,max=1024"`
		// ClaimConditions are extra claims the token must carry, each compared
		// exactly against its string value, e.g. {"environment": "production"}.
		ClaimConditions map[string]string `json:"claimConditions" validate:"max=16,dive,keys,min=1,max=255,endkeys,min=1,max=1024"`
	}

	FederatedCredentialOut struct {
		ID              uuid.UUID         `json:"id"`
		UserID          uuid.UUID         `json:"userId"`
		Name            string            `json:"name"`
		Issuer          string            `json:"issuer"`
		Subject         string            `json:"subject"`
		Audience        string            `json:"audience"`
		ClaimConditions map[string]string `json:"claimConditions"`
		CreatedAt       time.Time         `json:"createdAt"`
		LastUsedAt      *time.Time        `json:"lastUsedAt"      extensions:"x-nullable"`
	}
)

func (r *FederatedCredentialRepository) Create(ctx context.Context, userID uuid.UUID, in FederatedCredentialCreate) (FederatedCredentialOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.FederatedCredentialRepository.Create",
		trace.WithAttributes(
			attribute.String("user.id", userID.String()),
			attribute.String("federated_credential.issuer", in.Issuer),
			attribute.Int("federated_credential.claim_conditions.count", len(in.ClaimConditions)),
		))
	defer span.End()

	q := r.db.FederatedCredential.Create().
		SetUserID(userID).
		SetName(in.Name).
		SetIssuer(in.Issuer).
		SetSubject(in.Subject).
		SetAudience(in.Audience)
	if len(in.ClaimConditions) > 0 {
		q.SetClaimConditions(in.ClaimConditions)
	}

	c, err := q.Save(ctx)
	if err != nil {
		recordSpanError(span, err)
		return FederatedCredentialOut{}, err
	}
	span.SetAttributes(attribute.String("federated_credential.id", c.ID.String()))
	return r.mapper.Map(c), nil
}

func (r *FederatedCredentialRepository) GetByUser(ctx context.Context, userID uuid.UUID) ([]FederatedCredentialOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.FederatedCredentialRepository.GetByUser",
		trace.WithAttributes(attribute.String("user.id", userID.String())))
	defer span.End()

	creds, err := r.db.FederatedCredential.Query().
		Where(federatedcredential.UserID(userID)).
		Order(ent.Desc(federatedcredential.FieldCreatedAt)).
		All(ctx)

	out, err := r.mapper.MapEachErr(creds, err)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}
	span.SetAttributes(attribute.Int("federated_credentials.count", len(out)))
	return out, nil
}

// GetWithUser returns the credential and its owner, loaded with the owner's
// group memberships so the caller can authenticate as them.
func (r *FederatedCredentialRepository) GetWithUser(ctx context.Context, id uuid.UUID) (FederatedCredentialOut, UserOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.FederatedCredentialRepository.GetWithUser",
		trace.WithAttributes(attribute.String("federated_credential.id", id.String())))
	defer span.End()

	c, err := r.db.FederatedCredential.Query().
		Where(federatedcredential.ID(id)).
		WithUser(func(uq *ent.UserQuery) {
			uq.WithGroups()
		}).
		Only(ctx)
	if err != nil {
		if !ent.IsNotFound(err) {
			recordSpanError(span, err)
		}
		return FederatedCredentialOut{}, UserOut{}, err
	}
	return r.mapper.Map(c), mapUserOut(c.Edges.User), nil
}

// Delete removes the user's credential. Its exchanged tokens are deleted with
// it (ON DELETE CASCADE), revoking them at once.
func (r *FederatedCredentialRepository) Delete(ctx context.Context, userID, id uuid.UUID) error {
	ctx, span := entityTracer().Start(ctx, "repo.FederatedCredentialRepository.Delete",
		trace.WithAttributes(
			attribute.String("user.id", userID.String()),
			attribute.String("federated_credential.id", id.String()),
		))
	defer span.End()

	deleted, err := r.db.FederatedCredential.Delete().
		Where(federatedcredential.UserID(userID), federatedcredential.ID(id)).
		Exec(ctx)
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	if deleted == 0 {
		return &ent.NotFoundError{}
	}
	return nil
}

// TouchLastUsed records a successful exchange. Best effort: callers should
// log failures rather than abort.
func (r *FederatedCredentialRepository) TouchLastUsed(ctx context.Context, id uuid.UUID, at time.Time) error {
	ctx, span := entityTracer().Start(ctx, "repo.FederatedCredentialRepository.TouchLastUsed",
		trace.WithAttributes(attribute.String("federated_credential.id", id.String())))
	defer span.End()

	err := r.db.FederatedCredential.UpdateOneID(id).SetLastUsedAt(at).Exec(ctx)
	if err != nil {
		recordSpanError(span, err)
	}
	return err
}

// CreateToken stores the hash of an exchanged token.
func (r *FederatedCredentialRepository) CreateToken(ctx context.Context, credentialID uuid.UUID, tokenHash []byte, expiresAt time.Time) error {
	ctx, span := entityTracer().Start(ctx, "repo.FederatedCredentialRepository.CreateToken",
		trace.WithAttributes(
			attribute.String("federated_credential.id", credentialID.String()),
			attribute.String("federated_token.expires_at", expiresAt.Format(time.RFC3339)),
		))
	defer span.End()

	err := r.db.FederatedToken.Create().
		SetCredentialID(credentialID).
		SetToken(tokenHash).
		SetExpiresAt(expiresAt).
		Exec(ctx)
	if err != nil {
		recordSpanError(span, err)
	}
	return err
}

// GetUserFromToken returns the user an unexpired exchanged token acts as, and
// the credential it was exchanged against. Expired tokens are reported as not
// found.
func (r *FederatedCredentialRepository) GetUserFromToken(ctx context.Context, tokenHash []byte) (UserOut, uuid.UUID, error) {
	ctx, span := entityTracer().Start(ctx, "repo.FederatedCredentialRepository.GetUserFromToken")
	defer span.End()

	tok, err := r.db.FederatedToken.Query().
		Where(
			federatedtoken.Token(tokenHash),
			federatedtoken.ExpiresAtGT(time.Now()),
		).
		WithCredential(func(cq *ent.FederatedCredentialQuery) {
			cq.WithUser(func(uq *ent.UserQuery) {
				uq.WithGroups()
			})
		}).
		Only(ctx)
	if err != nil {
		span.SetAttributes(attribute.Bool("federated_token.found", false))
		if !ent.IsNotFound(err) {
			recordSpanError(span, err)
		}
		return UserOut{}, uuid.Nil, err
	}

	out := mapUserOut(tok.Edges.Credential.Edges.User)
	span.SetAttributes(
		attribute.Bool("federated_token.found", true),
		attribute.String("federated_credential.id", tok.CredentialID.String()),
	)
	span.SetAttributes(userSpanAttrs(out)...)
	return out, tok.CredentialID, nil
}

// PurgeExpiredTokens deletes exchanged tokens past their expiry.
func (r *FederatedCredentialRepository) PurgeExpiredTokens(ctx context.Context) (int, error) {
	ctx, span := entityTracer().Start(ctx, "repo.FederatedCredentialRepository.PurgeExpiredTokens")
	defer span.End()

	n, err := r.db.FederatedToken.Delete().
		Where(federatedtoken.ExpiresAtLTE(time.Now())).
		Exec(ctx)
	if err != nil {
		recordSpanError(span, err)
		return 0, err
	}
	span.SetAttributes(attribute.Int("federated_tokens.purged", n))
	return n, nil
}
