package repo

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// External codes are pre-existing third-party codes (QR codes, barcodes,
// asset tags) that identify a single entity within a group. They are opt-in
// per group (Group.ExternalCodesEnabled); the API accepts and returns them
// regardless, the setting only controls whether the UI shows them.

// ExternalCodeMaxLen mirrors the column limit in the ent schema.
const ExternalCodeMaxLen = 255

// ErrExternalCodeConflict is returned when a code is already assigned to a
// different entity in the same group. It maps to HTTP 409.
var ErrExternalCodeConflict = errors.New("external code is already assigned to another entity")

func newExternalCodeConflictError() error {
	return validate.NewRequestError(ErrExternalCodeConflict, http.StatusConflict)
}

// IsExternalCodeConflict reports whether err is an external code conflict.
func IsExternalCodeConflict(err error) bool {
	if errors.Is(err, ErrExternalCodeConflict) {
		return true
	}
	// validate.RequestError doesn't unwrap, so look inside it explicitly.
	var reqErr *validate.RequestError
	return errors.As(err, &reqErr) && errors.Is(reqErr.Err, ErrExternalCodeConflict)
}

// NormalizeExternalCode trims surrounding whitespace and drops control
// characters. Hardware scanners commonly terminate a read with CR/LF or a tab,
// which must not become part of the stored code. The code is otherwise kept
// verbatim: codes are case-sensitive (URLs, base32 tags, ...).
func NormalizeExternalCode(code string) string {
	code = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, code)
	return strings.TrimSpace(code)
}

// validateExternalCode normalizes code and checks its length. The returned
// pointer is nil for an empty code, so the column is stored as NULL.
func validateExternalCode(code string) (*string, error) {
	code = NormalizeExternalCode(code)
	if code == "" {
		return nil, nil
	}
	// Bytes, not runes: the ent validator and the API's maxLength both limit
	// the encoded length, and a rune count would let multi-byte codes through
	// to a failing insert.
	if len(code) > ExternalCodeMaxLen {
		return nil, validate.NewFieldErrors(
			validate.NewFieldError("externalCode", "external code must be at most 255 characters"),
		)
	}
	return &code, nil
}

// assertExternalCodeAvailable fails with a conflict error when code is already
// used by an entity other than self within the group. self may be uuid.Nil for
// a create. The unique index is the real guarantee; this check exists to give
// a clean error before anything is written.
func assertExternalCodeAvailable(ctx context.Context, c *ent.EntityClient, gid, self uuid.UUID, code *string) error {
	if code == nil {
		return nil
	}

	q := c.Query().Where(
		entity.ExternalCode(*code),
		entity.HasGroupWith(group.ID(gid)),
	)
	if self != uuid.Nil {
		q = q.Where(entity.IDNEQ(self))
	}

	taken, err := q.Exist(ctx)
	if err != nil {
		return err
	}
	if taken {
		return newExternalCodeConflictError()
	}
	return nil
}

// validateExternalCodeChange handles the optional code of an update or patch.
// requested == nil means "leave the code alone" and returns nil. Otherwise the
// returned pointer is the normalized code, or nil to remove it.
func validateExternalCodeChange(ctx context.Context, c *ent.EntityClient, gid, self uuid.UUID, requested *string) (*string, error) {
	if requested == nil {
		return nil, nil
	}
	code, err := validateExternalCode(*requested)
	if err != nil {
		return nil, err
	}
	return code, assertExternalCodeAvailable(ctx, c, gid, self, code)
}

// applyExternalCodeChange writes the result of validateExternalCodeChange to
// an update mutation.
func applyExternalCodeChange(m *ent.EntityMutation, requested, code *string) {
	switch {
	case requested == nil:
		return
	case code == nil:
		m.ClearExternalCode()
	default:
		m.SetExternalCode(*code)
	}
}

// mapExternalCodeConstraintErr turns a unique-constraint violation caused by a
// concurrent write of the same code into the same conflict error the
// pre-check returns.
func mapExternalCodeConstraintErr(err error, code *string) error {
	if err == nil || code == nil {
		return err
	}
	if ent.IsConstraintError(err) && strings.Contains(err.Error(), "external_code") {
		return newExternalCodeConflictError()
	}
	return err
}

// GetOneByExternalCode returns the entity in the group that carries code. The
// code is normalized the same way it is on write, so a trailing newline from
// a hardware scanner still matches.
func (r *EntityRepository) GetOneByExternalCode(ctx context.Context, gid uuid.UUID, code string) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetOneByExternalCode",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.Int("external_code.length", len(code)),
		))
	defer span.End()

	code = NormalizeExternalCode(code)
	if code == "" {
		err := &ent.NotFoundError{}
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	out, err := r.getOne(ctx, entity.ExternalCode(code), entity.HasGroupWith(group.ID(gid)))
	recordSpanError(span, err)
	return out, err
}
