package parser

import (
	"html"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// isASCIIPunct reports whether b is a CommonMark ASCII punctuation character.
func isASCIIPunct(b byte) bool {
	switch b {
	case '!', '"', '#', '$', '%', '&', '\'', '(', ')', '*', '+', ',', '-', '.', '/',
		':', ';', '<', '=', '>', '?', '@', '[', '\\', ']', '^', '_', '`', '{', '|', '}', '~':
		return true
	}
	return false
}

// isUnicodePunct reports whether r is ASCII punctuation or in a Unicode P/S category per CommonMark.
func isUnicodePunct(r rune) bool {
	if r < 128 {
		return isASCIIPunct(byte(r))
	}
	return unicode.IsPunct(r) || unicode.IsSymbol(r)
}

// isUnicodeSpace reports whether r is a CommonMark Unicode whitespace character.
func isUnicodeSpace(r rune) bool {
	return r == '\t' || r == '\n' || r == '\f' || r == '\r' || r == ' ' || unicode.Is(unicode.Zs, r)
}

// decodeEntityAt attempts to decode an HTML5 named or numeric character reference
// starting at s[i] (which must be '&'). Returns decoded string, bytes consumed, and ok.
func decodeEntityAt(s string, i int) (string, int, bool) {
	if i >= len(s) || s[i] != '&' {
		return "", 0, false
	}
	rest := s[i+1:]
	if len(rest) == 0 {
		return "", 0, false
	}
	if rest[0] == '#' {
		if len(rest) < 2 {
			return "", 0, false
		}
		if rest[1] == 'x' || rest[1] == 'X' {
			// Hexadecimal numeric entity: &#x[0-9a-fA-F]{1,6};
			j := 2
			for j < len(rest) && j < 8 && isHexDigit(rest[j]) {
				j++
			}
			if j > 2 && j < len(rest) && rest[j] == ';' {
				v, err := strconv.ParseUint(rest[2:j], 16, 32)
				if err != nil {
					return "", 0, false
				}
				r := rune(v)
				if r == 0 || r > utf8.MaxRune || (r >= 0xD800 && r <= 0xDFFF) {
					r = '\uFFFD'
				}
				return string(r), j + 2, true
			}
			return "", 0, false
		}
		// Decimal numeric entity: &#[0-9]{1,7};
		j := 1
		for j < len(rest) && j < 8 && rest[j] >= '0' && rest[j] <= '9' {
			j++
		}
		if j > 1 && j < len(rest) && rest[j] == ';' {
			v, err := strconv.ParseUint(rest[1:j], 10, 32)
			if err != nil {
				return "", 0, false
			}
			r := rune(v)
			if r == 0 || r > utf8.MaxRune || (r >= 0xD800 && r <= 0xDFFF) {
				r = '\uFFFD'
			}
			return string(r), j + 2, true
		}
		return "", 0, false
	}

	// Named HTML5 entity: &[a-zA-Z][a-zA-Z0-9]{1,31};
	if !isASCIILetter(rest[0]) {
		return "", 0, false
	}
	j := 1
	for j < len(rest) && j < 33 && (isASCIILetter(rest[j]) || (rest[j] >= '0' && rest[j] <= '9')) {
		j++
	}
	if j >= 2 && j < len(rest) && rest[j] == ';' {
		raw := s[i : i+j+2]
		decoded := html.UnescapeString(raw)
		if decoded != raw {
			return decoded, j + 2, true
		}
	}
	return "", 0, false
}

// unescapeString resolves backslash escapes of ASCII punctuation and HTML character references.
func unescapeString(s string) string {
	if !strings.ContainsAny(s, "\\&") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && isASCIIPunct(s[i+1]) {
			b.WriteByte(s[i+1])
			i++
			continue
		}
		if s[i] == '&' {
			if decoded, n, ok := decodeEntityAt(s, i); ok {
				b.WriteString(decoded)
				i += n - 1
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

// normalizeRefLabel normalizes a CommonMark link reference label:
// trim leading/trailing whitespace, collapse internal whitespace runs to a single
// space, and Unicode case-fold.
func normalizeRefLabel(label string) string {
	fields := strings.Fields(label)
	if len(fields) == 0 {
		return ""
	}
	return strings.ToLower(strings.Join(fields, " "))
}
