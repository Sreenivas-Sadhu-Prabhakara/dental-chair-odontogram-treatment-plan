package chart

import (
	"strings"
	"unicode"
)

// Key folds a name, code or batch to the form two typings of one thing share:
// lower case, letters and digits only. "LOT-4471 b", "lot4471B" and "Lot 4471-B"
// are one batch.
func Key(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Lookalike reports two keys that differ but are probably the same thing typed
// differently: one wrong, missing or extra character, or a swap of two
// neighbouring characters, or one contained in the other.
func Lookalike(a, b string) bool {
	if a == "" || b == "" || a == b {
		return false
	}
	if len(a) >= 4 && len(b) >= 4 && (strings.Contains(a, b) || strings.Contains(b, a)) {
		return true
	}
	limit := 1
	if len([]rune(a)) >= 8 && len([]rune(b)) >= 8 {
		limit = 2
	}
	return distance(a, b) <= limit
}

// distance is the optimal-string-alignment edit distance: insert, delete,
// substitute, or swap two neighbours, each costing one.
func distance(a, b string) int {
	x, y := []rune(a), []rune(b)
	d := make([][]int, len(x)+1)
	for i := range d {
		d[i] = make([]int, len(y)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(x); i++ {
		for j := 1; j <= len(y); j++ {
			cost := 1
			if x[i-1] == y[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && x[i-1] == y[j-2] && x[i-2] == y[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(x)][len(y)]
}
