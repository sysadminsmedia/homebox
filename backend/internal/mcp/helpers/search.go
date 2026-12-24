package helpers

import (
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

var aliasGroups = [][]string{
	{"bike", "bicycle", "bici", "bicicleta"},
	{"car", "automobile", "coche", "auto", "automóvil"},
	{"computer", "pc", "computadora", "ordenador"},
	{"cellphone", "mobile phone", "phone", "celular", "móvil", "teléfono"},
	{"television", "tv", "televisor", "televisión"},
}

// SearchTag represents a tag entry used for matching search terms.
type SearchTag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func normalizeText(value string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	res, _, err := transform.String(t, strings.ToLower(strings.TrimSpace(value)))
	if err != nil {
		return strings.ToLower(strings.TrimSpace(value))
	}
	return res
}

func splitWords(value string) []string {
	normStr := normalizeText(value)
	return strings.FieldsFunc(normStr, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
}

func replaceStandaloneTerm(value, term, replacement string) (string, bool) {
	termKey := normalizeText(term)
	var b strings.Builder
	changed := false
	runesList := []rune(value)
	i := 0
	for i < len(runesList) {
		if unicode.IsSpace(runesList[i]) {
			b.WriteRune(runesList[i])
			i++
			continue
		}
		j := i
		for j < len(runesList) && !unicode.IsSpace(runesList[j]) {
			j++
		}
		word := string(runesList[i:j])
		if normalizeText(word) == termKey {
			b.WriteString(replacement)
			changed = true
		} else {
			b.WriteString(word)
		}
		i = j
	}
	return b.String(), changed
}

// BuildSearchTerms builds a bounded, case/accent-insensitive set of search terms,
// with the original query first.
func BuildSearchTerms(query string, alternateNames []string) []string {
	var terms []string
	seen := make(map[string]bool)
	add := func(term string) {
		trimmed := strings.TrimSpace(term)
		key := normalizeText(trimmed)
		if trimmed != "" && !seen[key] {
			seen[key] = true
			terms = append(terms, trimmed)
		}
	}

	add(query)
	for _, alt := range alternateNames {
		add(alt)
	}

	for _, group := range aliasGroups {
		seeds := append([]string(nil), terms...)
		matchedAlias := ""
		for _, alias := range group {
			aliasKey := normalizeText(alias)
			found := false
			for _, seed := range seeds {
				if normalizeText(seed) == aliasKey {
					found = true
					break
				}
				if _, ok := replaceStandaloneTerm(seed, alias, alias); ok {
					found = true
					break
				}
			}
			if found {
				matchedAlias = alias
				break
			}
		}
		if matchedAlias == "" {
			continue
		}
		matchedKey := normalizeText(matchedAlias)
		for _, seed := range seeds {
			for _, alias := range group {
				if normalizeText(seed) == matchedKey {
					add(alias)
				} else if expanded, ok := replaceStandaloneTerm(seed, matchedAlias, alias); ok {
					add(expanded)
				}
			}
		}
	}

	return terms
}

// FindRelevantTags finds tags whose complete name occurs as consecutive whole
// words inside any of the expanded search terms.
func FindRelevantTags(tagsResponse any, searchTerms []string) []SearchTag {
	var rawTags []any
	switch v := tagsResponse.(type) {
	case []any:
		rawTags = v
	case map[string]any:
		if items, ok := v["items"].([]any); ok {
			rawTags = items
		}
	}

	termWords := make([][]string, len(searchTerms))
	for i, term := range searchTerms {
		termWords[i] = splitWords(term)
	}

	relevant := make([]SearchTag, 0)
	seen := make(map[string]bool)
	for _, candidate := range rawTags {
		m, ok := candidate.(map[string]any)
		if !ok {
			continue
		}
		id, okID := m["id"].(string)
		name, okName := m["name"].(string)
		if !okID || !okName || id == "" || name == "" {
			continue
		}
		tagWords := splitWords(name)
		if len(tagWords) == 0 {
			continue
		}
		matched := false
		for _, tw := range termWords {
			for idx := 0; idx+len(tagWords) <= len(tw); idx++ {
				allEq := true
				for off, w := range tagWords {
					if tw[idx+off] != w {
						allEq = false
						break
					}
				}
				if allEq {
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
		if matched && !seen[id] {
			seen[id] = true
			relevant = append(relevant, SearchTag{ID: id, Name: name})
		}
	}
	return relevant
}

// MergeEntitySearchResults combines Homebox result pages without duplicating entities.
func MergeEntitySearchResults(results []map[string]any, searchTerms []string) map[string]any {
	merged := make(map[string]any)
	if len(results) > 0 && results[0] != nil {
		for k, v := range results[0] {
			merged[k] = v
		}
	}

	items := make([]any, 0)
	seenIDs := make(map[string]bool)
	for _, res := range results {
		rawItems, ok := res["items"].([]any)
		if !ok {
			continue
		}
		for _, item := range rawItems {
			if m, ok := item.(map[string]any); ok {
				if id, ok := m["id"].(string); ok && id != "" {
					if seenIDs[id] {
						continue
					}
					seenIDs[id] = true
				}
			}
			items = append(items, item)
		}
	}
	if searchTerms == nil {
		searchTerms = []string{}
	}
	merged["items"] = items
	merged["searchTerms"] = searchTerms
	return merged
}
