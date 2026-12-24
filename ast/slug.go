package ast

import (
	"strconv"
	"strings"
	"unicode"
)

// Slug converts heading text into a GitHub-compatible anchor slug:
// lowercased Unicode letters and digits, spaces mapped to '-', hyphens and
// underscores preserved, and other punctuation stripped.
func Slug(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
		case r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		case unicode.IsSpace(r):
			b.WriteByte('-')
		}
	}
	return b.String()
}

// Slugger generates unique GitHub-style heading slugs within a single document,
// appending "-1", "-2", ... on duplicates.
type Slugger struct {
	seen map[string]int
}

// NewSlugger returns an empty Slugger.
func NewSlugger() *Slugger {
	return &Slugger{seen: make(map[string]int)}
}

// Slug computes a unique slug for s and records it in the Slugger.
func (g *Slugger) Slug(s string) string {
	base := Slug(s)
	if g.seen == nil {
		g.seen = make(map[string]int)
	}
	n, exists := g.seen[base]
	if !exists {
		g.seen[base] = 1
		return base
	}
	for {
		candidate := base + "-" + strconv.Itoa(n)
		n++
		if _, taken := g.seen[candidate]; !taken {
			g.seen[base] = n
			g.seen[candidate] = 1
			return candidate
		}
	}
}

// Reset clears all previously seen slugs.
func (g *Slugger) Reset() {
	clear(g.seen)
}
