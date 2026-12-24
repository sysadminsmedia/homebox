package helpers

// SpendBucket aggregates purchase spend for a single vendor, location, tag, or month.
type SpendBucket struct {
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Total float64 `json:"total"`
	Count int     `json:"count"`
}
