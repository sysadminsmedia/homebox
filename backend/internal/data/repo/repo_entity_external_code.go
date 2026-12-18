package repo

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/samber/lo"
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
//
// It matches normalizeExternalCode in the frontend, which uses JavaScript's
// trim(): that also trims U+FEFF (byte order mark), which Go's TrimSpace keeps.
func NormalizeExternalCode(code string) string {
	code = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, code)
	return strings.TrimFunc(code, func(r rune) bool {
		return unicode.IsSpace(r) || r == '\uFEFF'
	})
}

// ErrExternalCodeHomeboxLink is returned for a code that is one of Homebox's
// own links. The scanner always opens those directly, so such a code could
// never be found by scanning.
var ErrExternalCodeHomeboxLink = errors.New("this is a Homebox link (item, location, tag or asset label) and cannot be used as an external code")

var (
	schemeRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*://`)
	pathRe   = regexp.MustCompile(`[^a-zA-Z0-9\-_/]`)
	// Pages with an ID that Homebox prints or shows QR codes for, at the end of
	// the path (anything may come before them, e.g. a sub-path install).
	homeboxEntityLinkRe = regexp.MustCompile(
		`/(?:item|location|tag|label|template)/[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}(?:/[A-Za-z-]+)?/?$`)
	homeboxAssetLinkRe = regexp.MustCompile(`/(?:a|assets)/\d+(?:-\d+)?/?$`)
)

// LooksLikeHomeboxLink reports whether code is a link to one of Homebox's own
// pages with an ID (/item/<id>, /location/<id>, /tag/<id>, /a/<asset id>, …),
// judged by the shape of the path only. It mirrors the frontend scanner: full
// http(s) URLs and protocol-less "host/path" payloads count; plain text and
// other schemes do not.
func LooksLikeHomeboxLink(code string) bool {
	code = NormalizeExternalCode(code)
	raw := code
	if schemeRe.MatchString(code) {
		lower := strings.ToLower(code)
		if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
			return false
		}
	} else {
		if strings.HasPrefix(code, "/") || !strings.Contains(code, "/") {
			return false
		}
		raw = "https://" + code
	}
	// Read the URL the way the browser does (WHATWG URL, used by the
	// scanner): backslashes count as slashes in http(s) URLs, the path keeps
	// its percent-encoding, and "." / ".." segments are resolved.
	raw = strings.ReplaceAll(raw, `\`, "/")
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	p := u.EscapedPath()
	if strings.Contains(p, "/.") {
		trailing := strings.HasSuffix(p, "/")
		p = path.Clean(p)
		if trailing && p != "/" {
			p += "/"
		}
	}
	p = pathRe.ReplaceAllString(p, "")
	return homeboxEntityLinkRe.MatchString(p) || homeboxAssetLinkRe.MatchString(p)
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
	// Bytes, like ent's MaxLen check on the column, so a long non-ASCII code
	// gets this field error instead of a database validation error.
	if len(code) > ExternalCodeMaxLen {
		return nil, validate.NewFieldErrors(
			validate.NewFieldError("externalCode", "external code is too long (at most 255 bytes; fewer characters for non-ASCII text)"),
		)
	}
	if LooksLikeHomeboxLink(code) {
		return nil, validate.NewFieldErrors(
			validate.NewFieldError("externalCode", ErrExternalCodeHomeboxLink.Error()),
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

// externalCodeOwnersBatchSize is the number of codes per lookup query.
var externalCodeOwnersBatchSize = 1000

// ExternalCodeOwners returns, for each of the given codes that is in use in
// the group, the import ref of the entity that carries it (one query, for
// checking a whole CSV sheet). Codes are expected to be normalized.
// ExternalCodeOwner is the entity that carries a code, as needed to check a
// CSV sheet: its import ref (to recognize the row that updates it) and its
// name (to tell the user who has the code).
type ExternalCodeOwner struct {
	ImportRef string
	Name      string
}

func (r *EntityRepository) ExternalCodeOwners(ctx context.Context, gid uuid.UUID, codes []string) (map[string]ExternalCodeOwner, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.ExternalCodeOwners",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.Int("external_code.count", len(codes)),
		))
	defer span.End()

	owners := make(map[string]ExternalCodeOwner, len(codes))
	if len(codes) == 0 {
		return owners, nil
	}

	// In batches, so a large sheet stays well below the database's limit on
	// query parameters (65,535 in PostgreSQL).
	for _, batch := range lo.Chunk(codes, externalCodeOwnersBatchSize) {
		rows, err := r.db.Entity.Query().
			Where(entity.ExternalCodeIn(batch...), entity.HasGroupWith(group.ID(gid))).
			Select(entity.FieldExternalCode, entity.FieldImportRef, entity.FieldName).
			All(ctx)
		if err != nil {
			recordSpanError(span, err)
			return nil, err
		}
		for _, e := range rows {
			if e.ExternalCode != nil {
				owners[*e.ExternalCode] = ExternalCodeOwner{ImportRef: e.ImportRef, Name: e.Name}
			}
		}
	}
	return owners, nil
}
