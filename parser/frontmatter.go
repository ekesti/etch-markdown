package parser

import (
	"strings"

	"ekesti.dev/etch-markdown/ast"
)

// parseFrontmatter checks if src begins with a YAML (---) or TOML (+++)
// frontmatter block. Returns the parsed Frontmatter and the byte offset where
// the remaining Markdown document begins.
func parseFrontmatter(src string) (*ast.Frontmatter, int) {
	if len(src) < 4 {
		return nil, 0
	}
	var format ast.FrontmatterFormat
	var openDelim string
	switch {
	case strings.HasPrefix(src, "---\n") || strings.HasPrefix(src, "--- ") || strings.HasPrefix(src, "---\t"):
		// Opening line must be "---" plus optional spaces/tabs before newline.
		nl := strings.IndexByte(src, '\n')
		if nl < 0 || strings.Trim(src[3:nl], " \t") != "" {
			return nil, 0
		}
		format = ast.FrontmatterYAML
		openDelim = "---"
	case strings.HasPrefix(src, "+++\n") || strings.HasPrefix(src, "+++ ") || strings.HasPrefix(src, "+++\t"):
		nl := strings.IndexByte(src, '\n')
		if nl < 0 || strings.Trim(src[3:nl], " \t") != "" {
			return nil, 0
		}
		format = ast.FrontmatterTOML
		openDelim = "+++"
	default:
		return nil, 0
	}

	firstNL := strings.IndexByte(src, '\n')
	bodyStart := firstNL + 1
	pos := bodyStart
	for pos <= len(src) {
		lineEnd := strings.IndexByte(src[pos:], '\n')
		var line string
		var nextPos int
		if lineEnd < 0 {
			line = src[pos:]
			nextPos = len(src)
		} else {
			line = src[pos : pos+lineEnd]
			nextPos = pos + lineEnd + 1
		}
		trimmed := strings.TrimRight(line, " \t")
		closed := false
		if format == ast.FrontmatterYAML && (trimmed == "---" || trimmed == "...") {
			closed = true
		} else if format == ast.FrontmatterTOML && trimmed == openDelim {
			closed = true
		}
		if closed {
			raw := src[bodyStart:pos]
			// Trim trailing newline from Raw for clean display.
			rawTrimmed := strings.TrimSuffix(raw, "\n")
			fm := &ast.Frontmatter{
				Format: format,
				Raw:    rawTrimmed,
				Fields: parseFrontmatterFields(rawTrimmed, format),
				Span:   ast.Span{Start: 0, End: nextPos},
			}
			return fm, nextPos
		}
		if lineEnd < 0 {
			break
		}
		pos = nextPos
	}
	return nil, 0
}

// parseFrontmatterFields extracts simple top-level key/value pairs from YAML or
// TOML frontmatter for lightweight metadata badges without external dependencies.
func parseFrontmatterFields(raw string, format ast.FrontmatterFormat) []ast.FrontmatterField {
	if raw == "" {
		return nil
	}
	var fields []ast.FrontmatterField
	lines := strings.Split(raw, "\n")
	sep := byte(':')
	if format == ast.FrontmatterTOML {
		sep = '='
	}
	for _, line := range lines {
		if len(line) == 0 || line[0] == ' ' || line[0] == '\t' || line[0] == '#' {
			continue
		}
		idx := strings.IndexByte(line, sep)
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		if key == "" {
			continue
		}
		val := strings.TrimSpace(line[idx+1:])
		val = stripFrontmatterQuotes(val)
		fields = append(fields, ast.FrontmatterField{Key: key, Value: val})
	}
	return fields
}

func stripFrontmatterQuotes(v string) string {
	if len(v) >= 2 {
		if (v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'') {
			return v[1 : len(v)-1]
		}
	}
	return v
}
