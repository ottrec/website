package templates

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Server-side port of static/quickfilter.ts (the fuzzy quick filter shared by
// the /today feed and the activity landing pages), so a /today?f-q= link
// renders the same sessions the client shows. Keep the two in sync.

// quickNormalizeText mirrors text.ts normalizeText: NFD, combining diacritical
// marks (U+0300-U+036F) removed, lowercased.
func quickNormalizeText(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if r >= 0x300 && r <= 0x36f {
			continue
		}
		b.WriteString(strings.ToLower(string(r)))
	}
	return b.String()
}

// quickNorm mirrors quickfilter.ts quickNorm: normalized text with runs of
// anything but letters and digits collapsed to single spaces, trimmed.
func quickNorm(s string) string {
	var b strings.Builder
	sep := false
	for _, r := range quickNormalizeText(s) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			if sep && b.Len() > 0 {
				b.WriteByte(' ')
			}
			sep = false
			b.WriteRune(r)
		} else {
			sep = true
		}
	}
	return b.String()
}

// quickStem mirrors quickfilter.ts stem.
func quickStem(w string) string {
	r := []rune(w)
	if strings.HasPrefix(w, "mac") {
		r = append([]rune("mc"), r[3:]...)
	}
	undouble := func(v []rune) []rune {
		if len(v) > 2 && v[len(v)-1] == v[len(v)-2] {
			return v[:len(v)-1]
		}
		return v
	}
	s := string(r)
	switch {
	case len(r) > 5 && strings.HasSuffix(s, "ing"):
		r = undouble(r[:len(r)-3])
	case len(r) > 6 && strings.HasSuffix(s, "ers"):
		r = undouble(r[:len(r)-3])
	case len(r) > 5 && strings.HasSuffix(s, "er"):
		r = undouble(r[:len(r)-2])
	case len(r) > 4 && strings.HasSuffix(s, "es"):
		r = r[:len(r)-2]
	case len(r) > 3 && strings.HasSuffix(s, "s") && !strings.HasSuffix(s, "ss"):
		r = r[:len(r)-1]
	}
	if len(r) > 3 && r[len(r)-1] == 'e' {
		r = r[:len(r)-1]
	}
	return string(r)
}

// quickEditDist mirrors quickfilter.ts editDist (Levenshtein distance, giving
// up with max+1 once it exceeds max).
func quickEditDist(a, b []rune, max int) int {
	if d := len(a) - len(b); d > max || -d > max {
		return max + 1
	}
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for i := range prev {
		prev[i] = i
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		best := i
		for j := 1; j <= len(b); j++ {
			sub := 1
			if a[i-1] == b[j-1] {
				sub = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+sub)
			best = min(best, cur[j])
		}
		if best > max {
			return max + 1
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// quickToken mirrors quickfilter.ts QuickToken.
type quickToken struct {
	t, stem string
	k, ks   int
}

// quickTokens mirrors quickfilter.ts quickTokens.
func quickTokens(q string) []quickToken {
	fuzz := func(n int) int {
		switch {
		case n >= 7:
			return 2
		case n >= 4:
			return 1
		}
		return 0
	}
	var out []quickToken
	for _, t := range strings.Split(quickNorm(q), " ") {
		if t == "" {
			continue
		}
		st := quickStem(t)
		out = append(out, quickToken{t: t, stem: st, k: fuzz(len([]rune(t))), ks: fuzz(len([]rune(st)))})
	}
	return out
}

// quickTargetText mirrors quickfilter.ts QuickTarget.
type quickTargetText struct {
	text, compact string
	words, stems  []string
}

// quickTarget mirrors quickfilter.ts quickTarget.
func quickTarget(raw string) quickTargetText {
	text := quickNorm(raw)
	words := strings.Split(text, " ")
	stems := make([]string, len(words))
	for i, w := range words {
		stems[i] = quickStem(w)
	}
	return quickTargetText{text: text, compact: strings.ReplaceAll(text, " ", ""), words: words, stems: stems}
}

func quickTokenMatches(s quickTargetText, tok quickToken) bool {
	if strings.Contains(s.text, tok.t) || strings.Contains(s.compact, tok.t) {
		return true
	}
	t := []rune(tok.t)
	for i, w := range s.words {
		if strings.HasPrefix(s.stems[i], tok.stem) {
			return true
		}
		if tok.k == 0 {
			continue
		}
		wr := []rune(w)
		if quickEditDist(t, wr, tok.k) <= tok.k {
			return true
		}
		if len(wr) > len(t) && quickEditDist(t, wr[:len(t)], tok.k) <= tok.k {
			return true
		}
		if tok.ks != 0 && quickEditDist([]rune(tok.stem), []rune(s.stems[i]), tok.ks) <= tok.ks {
			return true
		}
	}
	return false
}

// quickMatch mirrors quickfilter.ts quickMatch: every token must match.
func quickMatch(s quickTargetText, tokens []quickToken) bool {
	for _, tok := range tokens {
		if !quickTokenMatches(s, tok) {
			return false
		}
	}
	return true
}
