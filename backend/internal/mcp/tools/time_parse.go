package tools

import (
	"fmt"
	"time"
)

func parseFlexibleTime(s string) (time.Time, error) {
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized date/time format %q (expected RFC3339 or YYYY-MM-DD)", s)
}

// timeArg parses the date argument key, returning def when it is absent. A value
// that cannot be parsed is an error rather than being silently ignored.
func timeArg(args map[string]any, key string, def time.Time) (time.Time, error) {
	s, ok := getString(args, key)
	if !ok || s == "" {
		return def, nil
	}
	t, err := parseFlexibleTime(s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s: %w", key, err)
	}
	return t, nil
}
