package repo

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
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
	"golang.org/x/net/idna"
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
	rest := code
	if m := schemeRe.FindString(code); m != "" {
		lower := strings.ToLower(m)
		if lower != "http://" && lower != "https://" {
			return false
		}
		rest = code[len(m):]
	} else if strings.HasPrefix(code, "/") || !strings.Contains(code, "/") {
		return false
	}
	// Browsers don't parse every URL alike. A code that any of them would
	// open as a Homebox page could never be found by scanning there, so it
	// counts as a link.
	for _, b := range browserURLParsers {
		p, ok := browserURLPath(rest, b)
		if !ok {
			continue
		}
		p = pathRe.ReplaceAllString(p, "")
		if homeboxEntityLinkRe.MatchString(p) || homeboxAssetLinkRe.MatchString(p) {
			return true
		}
	}
	return false
}

// browserURLParser holds where a browser's URL parser departs from the URL
// standard in ways that matter here (checked against Chromium 158, Firefox
// 155 and WebKit 26.6).
type browserURLParser struct {
	encodePipe     bool // percent-encodes "|" in the path
	spaceInHost    bool // accepts a space in the host
	strictPunycode bool // rejects malformed punycode labels ("xn--b")
}

var browserURLParsers = []browserURLParser{
	{encodePipe: true, spaceInHost: true}, // Chromium
	{strictPunycode: true},                // Firefox
	{},                                    // WebKit
}

// browserURLPath returns the path of an http(s) URL the way the browser's URL
// parser (WHATWG URL, used by the scanner) reports it, given the part after
// "scheme://". ok is false when the browser would reject the URL's host. The
// path is not decoded: backslashes count as slashes, characters outside the
// path set are percent-encoded, malformed escapes stay as they are, and "."
// and ".." segments (also written as %2e) are resolved.
func browserURLPath(rest string, b browserURLParser) (string, bool) {
	rest = strings.ReplaceAll(rest, `\`, "/")
	rest = strings.TrimLeft(rest, "/")
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	if !validBrowserAuthority(rest[:end], b) {
		return "", false
	}
	p := rest[end:]
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}

	var segments []string
	parts := strings.Split(p, "/")
	if len(parts) > 0 && parts[0] == "" {
		parts = parts[1:] // the path starts with "/"
	}
	for i, seg := range parts {
		last := i == len(parts)-1
		switch strings.ToLower(seg) {
		case "..", ".%2e", "%2e.", "%2e%2e":
			if len(segments) > 0 {
				segments = segments[:len(segments)-1]
			}
			if last {
				segments = append(segments, "")
			}
		case ".", "%2e":
			if last {
				segments = append(segments, "")
			}
		default:
			segments = append(segments, encodeBrowserPathSegment(seg, b.encodePipe))
		}
	}
	return "/" + strings.Join(segments, "/"), true
}

// encodeBrowserPathSegment percent-encodes what the browser encodes in a
// path: controls, space, ", <, >, `, {, } and everything outside ASCII, and
// with encodePipe also "|" (as Chromium does).
func encodeBrowserPathSegment(seg string, encodePipe bool) string {
	var b strings.Builder
	for i := 0; i < len(seg); i++ {
		c := seg[i]
		if c <= 0x20 || c >= 0x7f || strings.IndexByte("\"<>`{}", c) >= 0 || (encodePipe && c == '|') {
			fmt.Fprintf(&b, "%%%02X", c)
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// validBrowserAuthority reports whether the browser accepts "userinfo@host:port"
// of an http(s) URL: a host is required and the port must fit 16 bits.
func validBrowserAuthority(auth string, b browserURLParser) bool {
	if i := strings.LastIndexByte(auth, '@'); i >= 0 {
		auth = auth[i+1:]
	}
	host, port := auth, ""
	if strings.HasPrefix(auth, "[") {
		i := strings.IndexByte(auth, ']')
		if i < 0 {
			return false
		}
		host, port = auth[:i+1], strings.TrimPrefix(auth[i+1:], ":")
		if len(auth) > i+1 && auth[i+1] != ':' {
			return false
		}
		// Brackets hold an IPv6 address only, without a zone.
		addr, err := netip.ParseAddr(host[1 : len(host)-1])
		if err != nil || !addr.Is6() || addr.Zone() != "" {
			return false
		}
	} else if i := strings.LastIndexByte(auth, ':'); i >= 0 {
		host, port = auth[:i], auth[i+1:]
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 0 || n > 65535 || strings.TrimLeft(port, "0123456789") != "" {
			return false
		}
	}
	if host == "" {
		return false
	}
	if strings.HasPrefix(host, "[") {
		return true
	}
	return validBrowserHost(host, b)
}

// validBrowserHost reports whether the browser accepts a (non-IPv6) host.
func validBrowserHost(host string, b browserURLParser) bool {
	decoded, err := url.PathUnescape(host)
	if err != nil {
		return false
	}
	// A non-ASCII host is mapped with UTS #46 (IDNA). Without strict punycode
	// an ASCII one is only lowercased (malformed "xn--" labels pass).
	ascii := strings.ToLower(decoded)
	if b.strictPunycode || strings.ContainsFunc(decoded, func(r rune) bool { return r >= 0x80 }) {
		ascii, err = browserIDNA.ToASCII(decoded)
		if err != nil || ascii == "" {
			return false
		}
		// A label the mapping emptied (such as a soft hyphen) is rejected.
		in := strings.Split(hostDots.Replace(decoded), ".")
		out := strings.Split(ascii, ".")
		if len(in) == len(out) {
			for i := range in {
				if in[i] != "" && out[i] == "" {
					return false
				}
			}
		}
	}
	if ascii == "" {
		return false
	}
	// Forbidden domain code points of the URL standard.
	if strings.ContainsFunc(ascii, func(r rune) bool {
		return r < 0x20 || r == 0x7f || (r == ' ' && !b.spaceInHost) || strings.ContainsRune("#%/:<>?@[\\]^|", r)
	}) {
		return false
	}
	labels := strings.Split(ascii, ".")
	// A host whose last label is a number must be a valid IPv4 address.
	if len(labels) > 1 && labels[len(labels)-1] == "" {
		labels = labels[:len(labels)-1]
	}
	if _, isNum := browserIPv4Number(labels[len(labels)-1]); isNum {
		return validBrowserIPv4(labels)
	}
	return true
}

// browserIPv4Number parses one part of an IPv4 host as the URL standard
// does: decimal, 0x hexadecimal or 0-prefixed octal.
func browserIPv4Number(part string) (uint64, bool) {
	if part == "" {
		return 0, false
	}
	base := 10
	switch {
	case len(part) >= 2 && (part[:2] == "0x" || part[:2] == "0X"):
		part, base = part[2:], 16
		if part == "" {
			return 0, true
		}
	case len(part) >= 2 && part[0] == '0':
		part, base = part[1:], 8
	}
	n, err := strconv.ParseUint(part, base, 64)
	if err != nil {
		if errors.Is(err, strconv.ErrRange) {
			return ^uint64(0), true
		}
		return 0, false
	}
	return n, true
}

func validBrowserIPv4(parts []string) bool {
	if len(parts) > 4 {
		return false
	}
	for i, part := range parts {
		n, ok := browserIPv4Number(part)
		if !ok {
			return false
		}
		if i < len(parts)-1 {
			if n > 255 {
				return false
			}
		} else if n >= 1<<(8*(5-len(parts))) {
			return false
		}
	}
	return true
}

// hostDots maps the dots that UTS #46 treats as label separators to ".".
var hostDots = strings.NewReplacer("\u3002", ".", "\uff0e", ".", "\uff61", ".")

// browserIDNA is the domain-to-ASCII step of the URL standard: UTS #46,
// nontransitional, without STD3 rules, hyphen or DNS length checks.
var browserIDNA = idna.New(
	idna.MapForLookup(),
	idna.Transitional(false),
	idna.StrictDomainName(false),
	idna.CheckHyphens(false),
	idna.CheckJoiners(true),
	idna.BidiRule(),
	idna.VerifyDNSLength(false),
)

// validateExternalCode normalizes code and checks its length. The returned
// pointer is nil for an empty code, so the column is stored as NULL.
func validateExternalCode(code string) (*string, error) {
	code = NormalizeExternalCode(code)
	if code == "" {
		return nil, nil
	}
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
