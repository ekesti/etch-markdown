// Package parser implements a CommonMark 0.31.2 + GFM + Extensions Markdown
// parser powered by github.com/yuin/goldmark (with extensions for LaTeX math,
// GitHub callouts/alerts, footnotes, frontmatter, definition lists, and
// highlights) plus an incremental StreamParser for live streaming.
//
// It depends strictly on ekesti.dev/etch-markdown/ast, github.com/yuin/goldmark,
// and the Go standard library.
package parser

import (
	"strings"

	"ekesti.dev/etch-markdown/ast"
)

// Options configures optional Markdown extensions.
type Options struct {
	// GFM enables GitHub Flavored Markdown tables, task lists, strikethrough, and extended autolinks.
	GFM bool
	// Math enables LaTeX display math ($$...$$, \[...\]) and inline math ($...$, \(...\)).
	Math bool
	// Callouts enables GitHub-style alert callouts (> [!NOTE|TIP|IMPORTANT|WARNING|CAUTION]).
	Callouts bool
	// Footnotes enables footnote references ([^label]) and definitions ([^label]: ...).
	Footnotes bool
	// Frontmatter enables leading YAML (---) and TOML (+++) document frontmatter.
	Frontmatter bool
	// DefinitionLists enables PHP Markdown Extra / Pandoc definition lists (Term\n: Def).
	DefinitionLists bool
	// Highlight enables ==highlighted== inline spans.
	Highlight bool
	// HardWraps treats single newlines inside paragraphs as hard line breaks.
	HardWraps bool
}

// DefaultOptions returns the recommended full-featured parser configuration.
func DefaultOptions() Options {
	return Options{
		GFM:             true,
		Math:            true,
		Callouts:        true,
		Footnotes:       true,
		Frontmatter:     true,
		DefinitionLists: true,
		Highlight:       true,
		HardWraps:       false,
	}
}

// Parse parses src using DefaultOptions.
func Parse(src string) *ast.Document {
	return ParseWithOptions(src, DefaultOptions())
}

// ParseBytes parses src using DefaultOptions.
func ParseBytes(src []byte) *ast.Document {
	return ParseWithOptions(string(src), DefaultOptions())
}

// ParseWithOptions parses src into an immutable ast.Document.
func ParseWithOptions(src string, opts Options) *ast.Document {
	norm := normalizeInput(src)
	doc := parseDocument(norm, opts, nil, 0, 0)
	doc.StableCount = len(doc.Blocks)
	return doc
}

// ParseInlines parses a single inline Markdown snippet using DefaultOptions.
func ParseInlines(src string) []ast.Inline {
	return ParseInlinesWithOptions(src, DefaultOptions())
}

// ParseInlinesWithOptions parses a single inline Markdown snippet.
func ParseInlinesWithOptions(src string, opts Options) []ast.Inline {
	norm := normalizeInput(src)
	return parseInlinesGoldmark(norm, opts)
}

// normalizeInput converts CRLF and CR line endings to LF and replaces NUL bytes
// with U+FFFD per CommonMark section 2.3.
func normalizeInput(s string) string {
	if !strings.ContainsAny(s, "\r\x00") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\r':
			b.WriteByte('\n')
			if i+1 < len(s) && s[i+1] == '\n' {
				i++
			}
		case 0:
			b.WriteRune('\uFFFD')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
