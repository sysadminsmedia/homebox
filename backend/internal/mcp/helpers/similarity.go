package helpers

// Levenshtein computes the edit distance between two strings (rune-safe).
func Levenshtein(a, b string) int {
	ra := []rune(a)
	rb := []rune(b)
	m, n := len(ra), len(rb)
	dp := make([]int, n+1)
	for j := 0; j <= n; j++ {
		dp[j] = j
	}
	for i := 1; i <= m; i++ {
		diag := dp[0]
		dp[0] = i
		for j := 1; j <= n; j++ {
			temp := dp[j]
			if ra[i-1] == rb[j-1] {
				dp[j] = diag
			} else {
				minVal := diag
				if dp[j] < minVal {
					minVal = dp[j]
				}
				if dp[j-1] < minVal {
					minVal = dp[j-1]
				}
				dp[j] = 1 + minVal
			}
			diag = temp
		}
	}
	return dp[n]
}

// IdCandidate is a real entity ID and optional name used for fuzzy suggestions.
type IdCandidate struct {
	ID   string
	Name string
}

const maxSuggestionDistance = 8

// FindClosestId returns the real ID closest to a possibly-mistyped one, or nil
// when nothing is within maxSuggestionDistance.
func FindClosestId(badId string, candidates []IdCandidate) *IdCandidate {
	var best *IdCandidate
	bestDist := maxSuggestionDistance + 1
	for i := range candidates {
		c := &candidates[i]
		if c.ID == badId {
			continue
		}
		d := Levenshtein(badId, c.ID)
		if d < bestDist {
			bestDist = d
			best = c
		}
	}
	return best
}
