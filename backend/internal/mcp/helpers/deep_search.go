package helpers

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DeepSearchFilter is a single structured filter for deepSearchItems.
type DeepSearchFilter struct {
	Field    string `json:"field"`
	Operator string `json:"operator"` // contains, equals, gt, gte, lt, lte
	Value    any    `json:"value"`    // string, number, bool
}

// DeepSearchOptions configures exhaustive client-side entity filtering.
type DeepSearchOptions struct {
	Q               string             `json:"q,omitempty"`
	Filters         []DeepSearchFilter `json:"filters,omitempty"`
	Match           string             `json:"match,omitempty"` // "all" (default) or "any"
	IncludeArchived bool               `json:"includeArchived,omitempty"`
}

// EntityReader is the minimal interface required by DeepSearchItems.
type EntityReader interface {
	GetJSON(ctx context.Context, path string, query url.Values, out any) error
}

func scalarValues(value any) []any {
	switch v := value.(type) {
	case string, float64, float32, int, int64, bool:
		return []any{v}
	case []any:
		var out []any
		for _, elem := range v {
			out = append(out, scalarValues(elem)...)
		}
		return out
	case map[string]any:
		var out []any
		for _, elem := range v {
			out = append(out, scalarValues(elem)...)
		}
		return out
	default:
		return nil
	}
}

func scalarToString(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case bool:
		return strconv.FormatBool(val)
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(val), 'f', -1, 32)
	case int:
		return strconv.Itoa(val)
	case int64:
		return strconv.FormatInt(val, 10)
	default:
		return fmt.Sprint(val)
	}
}

func fieldValues(item map[string]any, field string) []any {
	parts := strings.Split(field, ".")
	var curr any = item
	for _, key := range parts {
		m, ok := curr.(map[string]any)
		if !ok {
			curr = nil
			break
		}
		val, exists := m[key]
		if !exists {
			curr = nil
			break
		}
		curr = val
	}
	if curr != nil {
		return scalarValues(curr)
	}

	targetName := normalizeText(field)
	rawFields, _ := item["fields"].([]any)
	for _, rf := range rawFields {
		cf, ok := rf.(map[string]any)
		if !ok {
			continue
		}
		name, _ := cf["name"].(string)
		if normalizeText(name) != targetName {
			continue
		}
		typ, _ := cf["type"].(string)
		switch typ {
		case "number":
			return scalarValues(cf["numberValue"])
		case "boolean":
			return scalarValues(cf["booleanValue"])
		case "text":
			return scalarValues(cf["textValue"])
		default:
			return scalarValues([]any{cf["textValue"], cf["numberValue"], cf["booleanValue"]})
		}
	}
	return nil
}

func comparableValue(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, !math.IsNaN(v) && !math.IsInf(v, 0)
	case float32:
		f := float64(v)
		return f, !math.IsNaN(f) && !math.IsInf(f, 0)
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case bool:
		if v {
			return 1, true
		}
		return 0, true
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return 0, false
		}
		if f, err := strconv.ParseFloat(trimmed, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return f, true
		}
		if t, ok := parseFlexibleDate(trimmed); ok {
			return float64(t.UnixMilli()), true
		}
		return 0, false
	default:
		return 0, false
	}
}

func parseFlexibleDate(s string) (time.Time, bool) {
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func matchesFilter(item map[string]any, filter DeepSearchFilter) bool {
	vals := fieldValues(item, filter.Field)
	wantNorm := normalizeText(scalarToString(filter.Value))
	for _, actual := range vals {
		switch filter.Operator {
		case "contains":
			if strings.Contains(normalizeText(scalarToString(actual)), wantNorm) {
				return true
			}
		case "equals":
			if normalizeText(scalarToString(actual)) == wantNorm {
				return true
			}
		case "gt", "gte", "lt", "lte":
			left, okL := comparableValue(actual)
			right, okR := comparableValue(filter.Value)
			if !okL || !okR {
				continue
			}
			switch filter.Operator {
			case "gt":
				if left > right {
					return true
				}
			case "gte":
				if left >= right {
					return true
				}
			case "lt":
				if left < right {
					return true
				}
			case "lte":
				if left <= right {
					return true
				}
			}
		}
	}
	return false
}

// MatchesDeepSearch checks whether an entity map satisfies query text and filters.
func MatchesDeepSearch(item map[string]any, query string, filters []DeepSearchFilter, match string) bool {
	queryMatches := true
	if query != "" {
		qNorm := normalizeText(query)
		queryMatches = false
		for _, val := range scalarValues(item) {
			if strings.Contains(normalizeText(scalarToString(val)), qNorm) {
				queryMatches = true
				break
			}
		}
	}
	if !queryMatches {
		return false
	}
	if len(filters) == 0 {
		return true
	}
	if match == "" {
		match = "all"
	}
	if match == "any" {
		for _, f := range filters {
			if matchesFilter(item, f) {
				return true
			}
		}
		return false
	}
	for _, f := range filters {
		if !matchesFilter(item, f) {
			return false
		}
	}
	return true
}

func isLocationMap(item map[string]any) bool {
	et, ok := item["entityType"].(map[string]any)
	if !ok {
		return false
	}
	b, _ := et["isLocation"].(bool)
	return b
}

// DeepSearchItems exhaustively fetches entity details, filters locally, and paginates matches.
func DeepSearchItems(
	ctx context.Context,
	reader EntityReader,
	candidateFilters url.Values,
	opts DeepSearchOptions,
	requestedPage int,
	requestedPageSize int,
) (map[string]any, error) {
	seenIDs := make(map[string]bool)
	var entityIDs []string
	page := 1
	total := 0

	for {
		q := url.Values{}
		for k, vals := range candidateFilters {
			q[k] = append([]string(nil), vals...)
		}
		if opts.IncludeArchived {
			q.Set("includeArchived", "true")
		}
		q.Set("page", strconv.Itoa(page))
		q.Set("pageSize", "200")

		var resp struct {
			Items []map[string]any `json:"items"`
			Total int              `json:"total"`
		}
		if err := reader.GetJSON(ctx, "/v1/entities", q, &resp); err != nil {
			return nil, err
		}
		for _, item := range resp.Items {
			id, _ := item["id"].(string)
			if id != "" && !seenIDs[id] {
				seenIDs[id] = true
				entityIDs = append(entityIDs, id)
			}
		}
		if resp.Total > 0 {
			total = resp.Total
		} else {
			total = len(entityIDs)
		}
		if len(resp.Items) == 0 || len(entityIDs) >= total {
			break
		}
		page++
	}

	details := make([]map[string]any, len(entityIDs))
	const batchSize = 10
	for start := 0; start < len(entityIDs); start += batchSize {
		end := start + batchSize
		if end > len(entityIDs) {
			end = len(entityIDs)
		}
		var wg sync.WaitGroup
		var firstErr error
		var errMu sync.Mutex
		for i := start; i < end; i++ {
			wg.Add(1)
			go func(idx int, id string) {
				defer wg.Done()
				var detail map[string]any
				if err := reader.GetJSON(ctx, "/v1/entities/"+id, nil, &detail); err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					errMu.Unlock()
					return
				}
				details[idx] = detail
			}(i, entityIDs[i])
		}
		wg.Wait()
		if firstErr != nil {
			return nil, firstErr
		}
	}

	matches := make([]map[string]any, 0)
	for _, item := range details {
		if item == nil || isLocationMap(item) {
			continue
		}
		if MatchesDeepSearch(item, opts.Q, opts.Filters, opts.Match) {
			matches = append(matches, item)
		}
	}

	start := (requestedPage - 1) * requestedPageSize
	if start > len(matches) {
		start = len(matches)
	}
	end := start + requestedPageSize
	if end > len(matches) {
		end = len(matches)
	}

	return map[string]any{
		"items":      matches[start:end],
		"page":       requestedPage,
		"pageSize":   requestedPageSize,
		"total":      len(matches),
		"scanned":    len(entityIDs),
		"deepSearch": true,
	}, nil
}
