package parser

import (
	"strings"
	"unicode/utf8"

	"ekesti.dev/etch-markdown/ast"
)

// lineOffsetSegment maps a single line slice inside a joined multi-line inline
// buffer back to its exact starting byte offset in the full document source.
type lineOffsetSegment struct {
	rawStart int
	srcStart int
}

// inlineParser parses inline Markdown content with exact source byte spans.
type inlineParser struct {
	src           string
	base          int // byte offset of src[0] in the full document (single-line fast path)
	segs          []lineOffsetSegment
	opts          Options
	refs          map[string]*ast.LinkRef
	footnotes     map[string]*ast.FootnoteDef
	onFootnoteRef func(label string) int // returns 1-based index if defined, else 0
	noLinks       bool                   // true while parsing children of a link
}

// delimNode represents an emphasis/strikethrough/highlight delimiter run in the
// CommonMark delimiter stack.
type delimNode struct {
	char      byte // '*', '_', '~', '='
	count     int
	origCount int
	canOpen   bool
	canClose  bool
	nodeIdx   int // index in out slice of the placeholder *ast.Text
	active    bool
}

// bracketNode represents an open '[' or '![' on the bracket stack.
type bracketNode struct {
	isImage      bool
	nodeIdx      int // index in out slice of the placeholder *ast.Text ("[" or "![")
	srcPos       int // index in p.src of '[' (or '!' for image)
	delimIdx     int // len(delims) at time of push
	active       bool
	bracketAfter bool
}

func (p *inlineParser) mapPos(rawPos int) int {
	if len(p.segs) == 0 {
		return p.base + rawPos
	}
	// Binary search for the last segment with seg.rawStart <= rawPos.
	lo, hi := 0, len(p.segs)
	for lo+1 < hi {
		mid := lo + (hi-lo)/2
		if p.segs[mid].rawStart <= rawPos {
			lo = mid
		} else {
			hi = mid
		}
	}
	seg := p.segs[lo]
	return seg.srcStart + (rawPos - seg.rawStart)
}

func (p *inlineParser) span(start, end int) ast.Span {
	return ast.Span{Start: p.mapPos(start), End: p.mapPos(end)}
}

func (p *inlineParser) parse() []ast.Inline {
	s := p.src
	if len(s) == 0 {
		return nil
	}
	var out []ast.Inline
	var delims []*delimNode
	var brackets []*bracketNode

	i := 0
	for i < len(s) {
		ch := s[i]
		switch ch {
		case '\\':
			// Backslash escape or inline math \(...\) or hard line break
			if i+1 < len(s) {
				next := s[i+1]
				if next == '\n' {
					out = append(out, &ast.HardBreak{Span: p.span(i, i+2)})
					i += 2
					i = skipSpaces(s, i)
					continue
				}
				if p.opts.Math && next == '(' {
					if tex, endIdx, ok := parseParenMath(s, i); ok {
						out = append(out, &ast.MathInline{
							Tex:       tex,
							Delimiter: `\(`,
							Span:      p.span(i, endIdx),
						})
						i = endIdx
						continue
					}
				}
				if isASCIIPunct(next) {
					out = append(out, &ast.Text{Value: string(next), Span: p.span(i, i+2)})
					i += 2
					continue
				}
			}
			out = append(out, &ast.Text{Value: `\`, Span: p.span(i, i+1)})
			i++

		case '\n':
			// Check for trailing 2+ spaces on previous Text node for HardBreak
			hard := p.opts.HardWraps
			if len(out) > 0 {
				if txt, ok := out[len(out)-1].(*ast.Text); ok {
					trimmed := strings.TrimRight(txt.Value, " ")
					spacesRemoved := len(txt.Value) - len(trimmed)
					if spacesRemoved >= 2 {
						hard = true
					}
					if spacesRemoved > 0 {
						txt.Value = trimmed
						txt.Span.End -= spacesRemoved
						if txt.Value == "" {
							out = out[:len(out)-1]
						}
					}
				}
			}
			sp := p.span(i, i+1)
			i++
			i = skipSpaces(s, i)
			if hard {
				out = append(out, &ast.HardBreak{Span: sp})
			} else {
				out = append(out, &ast.SoftBreak{Span: sp})
			}

		case '`':
			code, endIdx, ok := parseCodeSpan(s, i)
			if ok {
				out = append(out, &ast.CodeSpan{Code: code, Span: p.span(i, endIdx)})
				i = endIdx
				continue
			}
			// Unmatched backtick run: consume the whole run as literal text.
			j := i
			for j < len(s) && s[j] == '`' {
				j++
			}
			out = append(out, &ast.Text{Value: s[i:j], Span: p.span(i, j)})
			i = j

		case '$':
			if p.opts.Math {
				if tex, delim, endIdx, ok := parseDollarMath(s, i); ok {
					out = append(out, &ast.MathInline{
						Tex:       tex,
						Delimiter: delim,
						Span:      p.span(i, endIdx),
					})
					i = endIdx
					continue
				}
			}
			out = append(out, &ast.Text{Value: "$", Span: p.span(i, i+1)})
			i++

		case '<':
			if dest, label, email, endIdx, ok := parseCommonMarkAutolink(s, i); ok {
				out = append(out, &ast.AutoLink{
					Dest:  dest,
					Label: label,
					Email: email,
					Span:  p.span(i, endIdx),
				})
				i = endIdx
				continue
			}
			if raw, endIdx, ok := parseRawHTMLInline(s, i); ok {
				out = append(out, &ast.HTMLInline{Raw: raw, Span: p.span(i, endIdx)})
				i = endIdx
				continue
			}
			out = append(out, &ast.Text{Value: "<", Span: p.span(i, i+1)})
			i++

		case '&':
			if decoded, n, ok := decodeEntityAt(s, i); ok {
				out = append(out, &ast.Text{Value: decoded, Span: p.span(i, i+n)})
				i += n
				continue
			}
			out = append(out, &ast.Text{Value: "&", Span: p.span(i, i+1)})
			i++

		case '*', '_', '~', '=':
			if ch == '~' && !p.opts.GFM {
				out = append(out, &ast.Text{Value: "~", Span: p.span(i, i+1)})
				i++
				continue
			}
			if ch == '=' && !p.opts.Highlight {
				out = append(out, &ast.Text{Value: "=", Span: p.span(i, i+1)})
				i++
				continue
			}
			j := i
			for j < len(s) && s[j] == ch {
				j++
			}
			count := j - i
			// Highlight requires exactly 2 '='; GFM strikethrough allows 1 or 2 '~'.
			if ch == '=' && count != 2 {
				out = append(out, &ast.Text{Value: s[i:j], Span: p.span(i, j)})
				i = j
				continue
			}
			if ch == '~' && count > 2 {
				out = append(out, &ast.Text{Value: s[i:j], Span: p.span(i, j)})
				i = j
				continue
			}
			canOpen, canClose := scanDelimiterFlanking(s, i, j, ch)
			nodeIdx := len(out)
			out = append(out, &ast.Text{Value: s[i:j], Span: p.span(i, j)})
			if canOpen || canClose {
				delims = append(delims, &delimNode{
					char:      ch,
					count:     count,
					origCount: count,
					canOpen:   canOpen,
					canClose:  canClose,
					nodeIdx:   nodeIdx,
					active:    true,
				})
			}
			i = j

		case '!':
			if i+1 < len(s) && s[i+1] == '[' {
				nodeIdx := len(out)
				out = append(out, &ast.Text{Value: "![", Span: p.span(i, i+2)})
				brackets = append(brackets, &bracketNode{
					isImage:  true,
					nodeIdx:  nodeIdx,
					srcPos:   i,
					delimIdx: len(delims),
					active:   true,
				})
				i += 2
				continue
			}
			out = append(out, &ast.Text{Value: "!", Span: p.span(i, i+1)})
			i++

		case '[':
			// Check for footnote reference [^label]
			if p.opts.Footnotes && i+2 < len(s) && s[i+1] == '^' {
				if label, endIdx, ok := parseFootnoteRefToken(s, i); ok {
					idx := 0
					if p.onFootnoteRef != nil {
						idx = p.onFootnoteRef(label)
					} else if p.footnotes != nil {
						if fn := p.footnotes[label]; fn != nil {
							idx = fn.Index
						}
					}
					if idx > 0 {
						out = append(out, &ast.FootnoteRef{
							Label: label,
							Index: idx,
							Span:  p.span(i, endIdx),
						})
						i = endIdx
						continue
					}
				}
			}
			nodeIdx := len(out)
			out = append(out, &ast.Text{Value: "[", Span: p.span(i, i+1)})
			brackets = append(brackets, &bracketNode{
				isImage:  false,
				nodeIdx:  nodeIdx,
				srcPos:   i,
				delimIdx: len(delims),
				active:   true,
			})
			i++

		case ']':
			if newOut, newDelims, newBrackets, nextI, matched := p.closeBracket(s, i, out, delims, brackets); matched {
				out = newOut
				delims = newDelims
				brackets = newBrackets
				i = nextI
				continue
			}
			out = append(out, &ast.Text{Value: "]", Span: p.span(i, i+1)})
			i++

		default:
			// Scan plain text up to the next special character (or GFM autolink candidate).
			if p.opts.GFM && !p.noLinks {
				if dest, label, email, endIdx, ok := parseGFMAutolink(s, i); ok {
					out = append(out, &ast.AutoLink{
						Dest:  dest,
						Label: label,
						Email: email,
						Span:  p.span(i, endIdx),
					})
					i = endIdx
					continue
				}
			}
			start := i
			_, size := utf8.DecodeRuneInString(s[i:])
			if size <= 0 {
				size = 1
			}
			i += size
			for i < len(s) && !isInlineSpecial(s[i]) {
				if p.opts.GFM && !p.noLinks && isGFMAutolinkTrigger(s, i) {
					break
				}
				_, sz := utf8.DecodeRuneInString(s[i:])
				if sz <= 0 {
					sz = 1
				}
				i += sz
			}
			out = append(out, &ast.Text{Value: s[start:i], Span: p.span(start, i)})
		}
	}

	out = processDelimiters(out, delims, 0, 0)
	return coalesceInlines(out)
}

func isInlineSpecial(b byte) bool {
	switch b {
	case '\\', '\n', '`', '$', '<', '&', '*', '_', '~', '=', '!', '[', ']':
		return true
	}
	return false
}

func skipSpaces(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

// parseCodeSpan parses a CommonMark backtick code span starting at s[i] == '`'.
func parseCodeSpan(s string, i int) (string, int, bool) {
	openEnd := i
	for openEnd < len(s) && s[openEnd] == '`' {
		openEnd++
	}
	ticks := openEnd - i
	j := openEnd
	for j < len(s) {
		if s[j] == '`' {
			runEnd := j
			for runEnd < len(s) && s[runEnd] == '`' {
				runEnd++
			}
			if runEnd-j == ticks {
				content := s[openEnd:j]
				// Line endings are converted to spaces per CommonMark.
				if strings.ContainsRune(content, '\n') {
					content = strings.ReplaceAll(content, "\n", " ")
				}
				// Strip one leading and one trailing space if content has both and is not all spaces.
				if len(content) >= 2 && content[0] == ' ' && content[len(content)-1] == ' ' && strings.Trim(content, " ") != "" {
					content = content[1 : len(content)-1]
				}
				return content, runEnd, true
			}
			j = runEnd
			continue
		}
		j++
	}
	return "", 0, false
}

// parseParenMath parses inline \(...\) TeX math starting at s[i] == '\\' && s[i+1] == '('.
func parseParenMath(s string, i int) (string, int, bool) {
	j := i + 2
	for j+1 < len(s) {
		if s[j] == '\\' {
			if s[j+1] == ')' {
				tex := strings.TrimSpace(s[i+2 : j])
				if tex == "" {
					return "", 0, false
				}
				return tex, j + 2, true
			}
			j += 2
			continue
		}
		j++
	}
	return "", 0, false
}

// parseDollarMath parses inline $...$ or $$...$$ TeX math while avoiding
// false positives on currency expressions like "$5 and $10" or "$100-$200".
func parseDollarMath(s string, i int) (tex string, delim string, endIdx int, ok bool) {
	// Check for inline $$...$$ first.
	if i+1 < len(s) && s[i+1] == '$' {
		// Ensure it's not $$$ or empty.
		if i+2 < len(s) && s[i+2] == '$' {
			return "", "", 0, false
		}
		j := i + 2
		for j+1 < len(s) {
			if s[j] == '\\' {
				j += 2
				continue
			}
			if s[j] == '$' && s[j+1] == '$' {
				inner := strings.TrimSpace(s[i+2 : j])
				if inner == "" {
					return "", "", 0, false
				}
				return inner, "$$", j + 2, true
			}
			j++
		}
		return "", "", 0, false
	}

	// Single-dollar inline math: $...$
	// Rule 1: Opening $ must not be followed by whitespace or EOF.
	if i+1 >= len(s) || isMathSpace(s[i+1]) {
		return "", "", 0, false
	}
	// Rule 2: Opening $ must not be immediately preceded by an ASCII digit (e.g. "5$ and 10$").
	if i > 0 && isASCIIDigit(s[i-1]) {
		return "", "", 0, false
	}

	j := i + 1
	for j < len(s) {
		if s[j] == '\\' {
			if j+1 < len(s) {
				j += 2
				continue
			}
			break
		}
		if s[j] == '$' {
			// Rule 3: Closing $ must not be preceded by whitespace.
			if j == i+1 || isMathSpace(s[j-1]) {
				// Not a valid closer; keep searching? Per Pandoc, a space before $ means it's not a closer
				// and also likely currency like "$5 and $10", so stop if it's followed by a digit.
				if j+1 < len(s) && isASCIIDigit(s[j+1]) {
					return "", "", 0, false
				}
				j++
				continue
			}
			// Rule 4: Closing $ must not be followed by an ASCII digit (prevents "$5-$10", "$5/$10").
			if j+1 < len(s) && isASCIIDigit(s[j+1]) {
				return "", "", 0, false
			}
			// Rule 5: Closing $ must not be double $$ (that would be mismatched).
			if j+1 < len(s) && s[j+1] == '$' {
				j += 2
				continue
			}
			inner := s[i+1 : j]
			// Extra currency guard: if inner starts with digits/commas/dots and contains
			// whitespace + currency prose (e.g. "$5 and $10"), already prevented by Rules 3 & 4,
			// and check we didn't match across unescaped backticks.
			if inner == "" {
				return "", "", 0, false
			}
			return inner, "$", j + 1, true
		}
		j++
	}
	return "", "", 0, false
}

func isMathSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

// parseFootnoteRefToken parses [^label] at s[i], requiring a non-empty label
// without spaces, brackets, or newlines.
func parseFootnoteRefToken(s string, i int) (string, int, bool) {
	if i+2 >= len(s) || s[i] != '[' || s[i+1] != '^' {
		return "", 0, false
	}
	j := i + 2
	for j < len(s) {
		ch := s[j]
		if ch == ']' {
			if j == i+2 {
				return "", 0, false
			}
			return s[i+2 : j], j + 1, true
		}
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '[' || ch == '^' {
			return "", 0, false
		}
		j++
	}
	return "", 0, false
}

// parseCommonMarkAutolink parses <scheme:...> or <user@domain>.
func parseCommonMarkAutolink(s string, i int) (dest, label string, email bool, endIdx int, ok bool) {
	closeIdx := strings.IndexByte(s[i+1:], '>')
	if closeIdx <= 0 {
		return "", "", false, 0, false
	}
	inner := s[i+1 : i+1+closeIdx]
	end := i + 1 + closeIdx + 1
	if strings.ContainsAny(inner, " \t\n<>") {
		return "", "", false, 0, false
	}
	// URI autolink: scheme (2-32 chars, letter followed by letter/digit/+/-/.) + ':'
	if colon := strings.IndexByte(inner, ':'); colon >= 2 && colon <= 32 {
		scheme := inner[:colon]
		if isASCIILetter(scheme[0]) {
			valid := true
			for k := 1; k < len(scheme); k++ {
				c := scheme[k]
				if !isASCIILetter(c) && !isASCIIDigit(c) && c != '+' && c != '-' && c != '.' {
					valid = false
					break
				}
			}
			if valid {
				return inner, inner, false, end, true
			}
		}
	}
	// Email autolink: local@domain
	if at := strings.IndexByte(inner, '@'); at > 0 && at < len(inner)-1 && strings.IndexByte(inner[at+1:], '@') < 0 {
		domain := inner[at+1:]
		if strings.ContainsRune(domain, '.') && !strings.HasPrefix(domain, ".") && !strings.HasSuffix(domain, ".") {
			return "mailto:" + inner, inner, true, end, true
		}
	}
	return "", "", false, 0, false
}

// parseRawHTMLInline matches CommonMark inline raw HTML tags, comments, PI, declarations, CDATA.
func parseRawHTMLInline(s string, i int) (string, int, bool) {
	rest := s[i:]
	if len(rest) < 3 || rest[0] != '<' {
		return "", 0, false
	}
	// HTML comment <!-- ... -->
	if strings.HasPrefix(rest, "<!--") {
		if end := strings.Index(rest[4:], "-->"); end >= 0 {
			tot := 4 + end + 3
			return rest[:tot], i + tot, true
		}
		return "", 0, false
	}
	// Processing instruction <? ... ?>
	if strings.HasPrefix(rest, "<?") {
		if end := strings.Index(rest[2:], "?>"); end >= 0 {
			tot := 2 + end + 2
			return rest[:tot], i + tot, true
		}
		return "", 0, false
	}
	// CDATA <![CDATA[ ... ]]>
	if strings.HasPrefix(rest, "<![CDATA[") {
		if end := strings.Index(rest[9:], "]]>"); end >= 0 {
			tot := 9 + end + 3
			return rest[:tot], i + tot, true
		}
		return "", 0, false
	}
	// Declaration <!LETTER ... >
	if len(rest) >= 4 && rest[1] == '!' && isASCIILetter(rest[2]) {
		if end := strings.IndexByte(rest[3:], '>'); end >= 0 {
			tot := 3 + end + 1
			return rest[:tot], i + tot, true
		}
		return "", 0, false
	}
	// Closing tag </tagname ... >
	if rest[1] == '/' {
		if len(rest) < 4 || !isASCIILetter(rest[2]) {
			return "", 0, false
		}
		j := 3
		for j < len(rest) && (isASCIILetter(rest[j]) || isASCIIDigit(rest[j]) || rest[j] == '-') {
			j++
		}
		for j < len(rest) && (rest[j] == ' ' || rest[j] == '\t' || rest[j] == '\n') {
			j++
		}
		if j < len(rest) && rest[j] == '>' {
			return rest[:j+1], i + j + 1, true
		}
		return "", 0, false
	}
	// Open tag <tagname attrs...>
	if !isASCIILetter(rest[1]) {
		return "", 0, false
	}
	j := 2
	for j < len(rest) && (isASCIILetter(rest[j]) || isASCIIDigit(rest[j]) || rest[j] == '-') {
		j++
	}
	for j < len(rest) {
		wsStart := j
		for j < len(rest) && (rest[j] == ' ' || rest[j] == '\t' || rest[j] == '\n') {
			j++
		}
		if j >= len(rest) {
			return "", 0, false
		}
		if rest[j] == '>' {
			return rest[:j+1], i + j + 1, true
		}
		if rest[j] == '/' && j+1 < len(rest) && rest[j+1] == '>' {
			return rest[:j+2], i + j + 2, true
		}
		// Attribute requires preceding whitespace.
		if j == wsStart {
			return "", 0, false
		}
		// Attribute name
		if !isASCIILetter(rest[j]) && rest[j] != '_' && rest[j] != ':' {
			return "", 0, false
		}
		j++
		for j < len(rest) && (isASCIILetter(rest[j]) || isASCIIDigit(rest[j]) || rest[j] == '_' || rest[j] == '.' || rest[j] == ':' || rest[j] == '-') {
			j++
		}
		// Optional =value
		save := j
		for j < len(rest) && (rest[j] == ' ' || rest[j] == '\t' || rest[j] == '\n') {
			j++
		}
		if j < len(rest) && rest[j] == '=' {
			j++
			for j < len(rest) && (rest[j] == ' ' || rest[j] == '\t' || rest[j] == '\n') {
				j++
			}
			if j >= len(rest) {
				return "", 0, false
			}
			if rest[j] == '"' || rest[j] == '\'' {
				q := rest[j]
				j++
				end := strings.IndexByte(rest[j:], q)
				if end < 0 {
					return "", 0, false
				}
				j += end + 1
			} else {
				valStart := j
				for j < len(rest) && !strings.ContainsRune(" \t\n\"'=<>`", rune(rest[j])) {
					j++
				}
				if j == valStart {
					return "", 0, false
				}
			}
		} else {
			j = save
		}
	}
	return "", 0, false
}

// isGFMAutolinkTrigger quickly checks whether s[i:] could begin a GFM extended autolink.
func isGFMAutolinkTrigger(s string, i int) bool {
	if i > 0 {
		prev := s[i-1]
		if prev != ' ' && prev != '\t' && prev != '\n' && prev != '(' && prev != '*' && prev != '_' && prev != '~' {
			return false
		}
	}
	rest := s[i:]
	return strings.HasPrefix(rest, "http://") ||
		strings.HasPrefix(rest, "https://") ||
		strings.HasPrefix(rest, "www.")
}

// parseGFMAutolink parses GFM extended URL autolinks (http://, https://, www.).
func parseGFMAutolink(s string, i int) (dest, label string, email bool, endIdx int, ok bool) {
	if !isGFMAutolinkTrigger(s, i) {
		return "", "", false, 0, false
	}
	rest := s[i:]
	prefix := ""
	switch {
	case strings.HasPrefix(rest, "https://"):
		prefix = "https://"
	case strings.HasPrefix(rest, "http://"):
		prefix = "http://"
	case strings.HasPrefix(rest, "www."):
		prefix = "www."
	default:
		return "", "", false, 0, false
	}
	j := len(prefix)
	for j < len(rest) && rest[j] != ' ' && rest[j] != '\t' && rest[j] != '\n' && rest[j] != '<' && rest[j] != '>' {
		j++
	}
	raw := rest[:j]
	// Strip trailing GFM punctuation and unmatched closing parens.
	for len(raw) > len(prefix) {
		last := raw[len(raw)-1]
		if last == '?' || last == '!' || last == '.' || last == ',' || last == ':' || last == '*' || last == '_' || last == '~' {
			raw = raw[:len(raw)-1]
			continue
		}
		if last == ')' {
			opens := strings.Count(raw, "(")
			closes := strings.Count(raw, ")")
			if closes > opens {
				raw = raw[:len(raw)-1]
				continue
			}
		}
		if last == ';' {
			if amp := strings.LastIndexByte(raw, '&'); amp >= 0 && amp < len(raw)-1 {
				raw = raw[:amp]
				continue
			}
		}
		break
	}
	// Validate there is a valid domain with at least one dot (for www.) or host char.
	host := strings.TrimPrefix(raw, prefix)
	if host == "" {
		return "", "", false, 0, false
	}
	if prefix == "www." && !strings.ContainsRune(host, '.') {
		return "", "", false, 0, false
	}
	dest = raw
	if prefix == "www." {
		dest = "http://" + raw
	}
	return dest, raw, false, i + len(raw), true
}

// scanDelimiterFlanking computes CommonMark left/right flanking flags for s[start:end].
func scanDelimiterFlanking(s string, start, end int, ch byte) (canOpen, canClose bool) {
	var before, after rune
	if start == 0 {
		before = '\n'
	} else {
		before, _ = utf8.DecodeLastRuneInString(s[:start])
	}
	if end >= len(s) {
		after = '\n'
	} else {
		after, _ = utf8.DecodeRuneInString(s[end:])
	}

	beforeSpace := isUnicodeSpace(before)
	afterSpace := isUnicodeSpace(after)
	beforePunct := !beforeSpace && isUnicodePunct(before)
	afterPunct := !afterSpace && isUnicodePunct(after)

	leftFlanking := !afterSpace && (!afterPunct || beforeSpace || beforePunct)
	rightFlanking := !beforeSpace && (!beforePunct || afterSpace || afterPunct)

	switch ch {
	case '_':
		canOpen = leftFlanking && (!rightFlanking || beforePunct)
		canClose = rightFlanking && (!leftFlanking || afterPunct)
	case '*', '~', '=':
		canOpen = leftFlanking
		canClose = rightFlanking
	}
	return canOpen, canClose
}

// closeBracket handles a ']' at s[i] against the bracket stack for links and images.
func (p *inlineParser) closeBracket(
	s string,
	i int,
	out []ast.Inline,
	delims []*delimNode,
	brackets []*bracketNode,
) ([]ast.Inline, []*delimNode, []*bracketNode, int, bool) {
	if len(brackets) == 0 {
		return out, delims, brackets, i, false
	}
	opener := brackets[len(brackets)-1]
	brackets = brackets[:len(brackets)-1]

	if !opener.active {
		return out, delims, brackets, i, false
	}

	isImage := opener.isImage
	if !isImage && p.noLinks {
		return out, delims, brackets, i, false
	}

	var dest, title, refLabel string
	endIdx := i + 1
	matched := false

	// 1. Inline link/image: [text](dest "title")
	if endIdx < len(s) && s[endIdx] == '(' {
		if d, t, nextPos, ok := parseInlineLinkTail(s, endIdx); ok {
			dest, title, endIdx, matched = d, t, nextPos, true
		}
	}

	// 2. Reference link/image: [text][label], [label][], or shortcut [label]
	if !matched && len(p.refs) > 0 {
		if endIdx < len(s) && s[endIdx] == '[' {
			if rawLabel, nextPos, ok := parseBracketLabel(s, endIdx); ok {
				key := normalizeRefLabel(rawLabel)
				if key == "" {
					// Collapsed reference: [label][]
					key = normalizeRefLabel(s[opener.srcPos+bracketPrefixLen(isImage) : i])
				}
				if ref, ok := p.refs[key]; ok {
					dest, title, refLabel, endIdx, matched = ref.Dest, ref.Title, ref.Label, nextPos, true
				}
			}
		} else if !opener.bracketAfter {
			// Shortcut reference: [label]
			key := normalizeRefLabel(s[opener.srcPos+bracketPrefixLen(isImage) : i])
			if ref, ok := p.refs[key]; ok {
				dest, title, refLabel, matched = ref.Dest, ref.Title, ref.Label, true
			}
		}
	}

	if !matched {
		return out, delims, brackets, i, false
	}

	// Process emphasis/strikethrough delimiters inside the link/image label.
	out = processDelimiters(out, delims, opener.delimIdx, opener.nodeIdx+1)
	delims = delims[:opener.delimIdx]

	// Extract child nodes after the opener placeholder.
	children := coalesceInlines(out[opener.nodeIdx+1:])
	out = out[:opener.nodeIdx]

	sp := p.span(opener.srcPos, endIdx)
	if isImage {
		out = append(out, &ast.Image{
			Dest:     dest,
			Title:    title,
			Alt:      ast.PlainText(children),
			Children: children,
			Span:     sp,
		})
	} else {
		out = append(out, &ast.Link{
			Dest:     dest,
			Title:    title,
			RefLabel: refLabel,
			Children: children,
			Span:     sp,
		})
		// CommonMark: links cannot contain other links, so deactivate earlier '[' openers.
		for _, b := range brackets {
			if !b.isImage {
				b.active = false
			}
		}
	}

	return out, delims, brackets, endIdx, true
}

func bracketPrefixLen(isImage bool) int {
	if isImage {
		return 2
	}
	return 1
}

// parseInlineLinkTail parses `(dest "title")` starting at s[i] == '('.
func parseInlineLinkTail(s string, i int) (dest, title string, endIdx int, ok bool) {
	j := skipSpacesAndNewlines(s, i+1)
	if j >= len(s) {
		return "", "", 0, false
	}
	if s[j] == ')' {
		return "", "", j + 1, true
	}
	// Parse destination.
	d, nextJ, ok := parseLinkDestination(s, j)
	if !ok {
		return "", "", 0, false
	}
	j = nextJ
	wsBeforeTitle := j
	j = skipSpacesAndNewlines(s, j)
	if j >= len(s) {
		return "", "", 0, false
	}
	if s[j] == ')' {
		return d, "", j + 1, true
	}
	// Title requires at least one whitespace separator after destination.
	if j == wsBeforeTitle {
		return "", "", 0, false
	}
	t, nextJ, ok := parseLinkTitle(s, j)
	if !ok {
		return "", "", 0, false
	}
	j = skipSpacesAndNewlines(s, nextJ)
	if j < len(s) && s[j] == ')' {
		return d, t, j + 1, true
	}
	return "", "", 0, false
}

func skipSpacesAndNewlines(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n') {
		i++
	}
	return i
}

// parseLinkDestination parses either `<dest>` or bare balanced-parens dest.
func parseLinkDestination(s string, i int) (string, int, bool) {
	if i >= len(s) {
		return "", 0, false
	}
	if s[i] == '<' {
		j := i + 1
		for j < len(s) {
			if s[j] == '\\' && j+1 < len(s) {
				j += 2
				continue
			}
			if s[j] == '\n' || s[j] == '<' {
				return "", 0, false
			}
			if s[j] == '>' {
				return unescapeString(s[i+1 : j]), j + 1, true
			}
			j++
		}
		return "", 0, false
	}
	// Bare destination: no whitespace or control chars, balanced parens.
	j := i
	parens := 0
	for j < len(s) {
		ch := s[j]
		if ch <= 0x20 || ch == 0x7F {
			break
		}
		if ch == '\\' && j+1 < len(s) && isASCIIPunct(s[j+1]) {
			j += 2
			continue
		}
		if ch == '(' {
			parens++
			if parens > 32 {
				return "", 0, false
			}
		} else if ch == ')' {
			if parens == 0 {
				break
			}
			parens--
		}
		j++
	}
	if j == i || parens != 0 {
		return "", 0, false
	}
	return unescapeString(s[i:j]), j, true
}

// parseLinkTitle parses `"..."`, `'...'`, or `(...)`.
func parseLinkTitle(s string, i int) (string, int, bool) {
	if i >= len(s) {
		return "", 0, false
	}
	var closeCh byte
	switch s[i] {
	case '"':
		closeCh = '"'
	case '\'':
		closeCh = '\''
	case '(':
		closeCh = ')'
	default:
		return "", 0, false
	}
	j := i + 1
	for j < len(s) {
		if s[j] == '\\' && j+1 < len(s) {
			j += 2
			continue
		}
		if closeCh == ')' && s[j] == '(' {
			return "", 0, false
		}
		if s[j] == closeCh {
			return unescapeString(s[i+1 : j]), j + 1, true
		}
		j++
	}
	return "", 0, false
}

// parseBracketLabel parses `[label]` starting at s[i] == '['.
func parseBracketLabel(s string, i int) (string, int, bool) {
	if i >= len(s) || s[i] != '[' {
		return "", 0, false
	}
	j := i + 1
	for j < len(s) && j-i <= 999 {
		if s[j] == '\\' && j+1 < len(s) {
			j += 2
			continue
		}
		if s[j] == '[' {
			return "", 0, false
		}
		if s[j] == ']' {
			return s[i+1 : j], j + 1, true
		}
		j++
	}
	return "", 0, false
}

// processDelimiters implements CommonMark's emphasis/strong/strikethrough/highlight
// delimiter matching on delims[stackBottom:] and compacts out[outBottom:].
func processDelimiters(out []ast.Inline, delims []*delimNode, stackBottom, outBottom int) []ast.Inline {
	if stackBottom >= len(delims) {
		return out
	}
	openersBottom := make(map[[3]int]int)
	closerIdx := stackBottom
	for closerIdx < len(delims) {
		closer := delims[closerIdx]
		if !closer.active || !closer.canClose || closer.count == 0 {
			closerIdx++
			continue
		}

		// Search backward for matching opener.
		key := [3]int{int(closer.char), closer.origCount % 3, boolToInt(closer.canOpen)}
		bottom := stackBottom
		if b, ok := openersBottom[key]; ok && b > bottom {
			bottom = b
		}

		openerIdx := closerIdx - 1
		found := false
		for openerIdx >= bottom {
			opener := delims[openerIdx]
			if opener.active && opener.canOpen && opener.count > 0 && opener.char == closer.char {
				if canMatchDelims(opener, closer) {
					found = true
					break
				}
			}
			openerIdx--
		}

		if !found {
			openersBottom[key] = closerIdx
			if !closer.canOpen {
				closer.active = false
			}
			closerIdx++
			continue
		}

		opener := delims[openerIdx]
		useDelims := 1
		switch closer.char {
		case '*', '_':
			if opener.count >= 2 && closer.count >= 2 {
				useDelims = 2
			}
		case '~':
			useDelims = opener.count // exact match guaranteed by canMatchDelims
		case '=':
			useDelims = 2
		}

		// Consume delimiters from opener and closer Text placeholders.
		openTxt := out[opener.nodeIdx].(*ast.Text)
		closeTxt := out[closer.nodeIdx].(*ast.Text)

		openSpanStart := openTxt.Span.End - useDelims
		closeSpanEnd := closeTxt.Span.Start + useDelims

		opener.count -= useDelims
		closer.count -= useDelims
		openTxt.Value = openTxt.Value[:len(openTxt.Value)-useDelims]
		openTxt.Span.End -= useDelims
		closeTxt.Value = closeTxt.Value[useDelims:]
		closeTxt.Span.Start += useDelims

		// Collect wrapped children between opener and closer.
		var children []ast.Inline
		if opener.nodeIdx+1 < closer.nodeIdx {
			rawChildren := out[opener.nodeIdx+1 : closer.nodeIdx]
			children = make([]ast.Inline, 0, len(rawChildren))
			for _, c := range rawChildren {
				if c == nil {
					continue
				}
				if t, ok := c.(*ast.Text); ok && t.Value == "" {
					continue
				}
				children = append(children, c)
			}
			children = coalesceInlines(children)
		}

		sp := ast.Span{Start: openSpanStart, End: closeSpanEnd}
		var wrapped ast.Inline
		switch closer.char {
		case '*', '_':
			if useDelims == 2 {
				wrapped = &ast.Strong{Children: children, Span: sp}
			} else {
				wrapped = &ast.Emphasis{Children: children, Span: sp}
			}
		case '~':
			wrapped = &ast.Strikethrough{Children: children, Span: sp}
		case '=':
			wrapped = &ast.Highlight{Children: children, Span: sp}
		}

		// Replace interior slice with the wrapped node; nil out consumed slots so
		// remaining delimiter nodeIdx indices stay valid without shifting!
		if opener.nodeIdx+1 < closer.nodeIdx {
			out[opener.nodeIdx+1] = wrapped
			for k := opener.nodeIdx + 2; k < closer.nodeIdx; k++ {
				out[k] = nil
			}
		}
		// Deactivate any delimiters strictly between opener and closer.
		for k := openerIdx + 1; k < closerIdx; k++ {
			delims[k].active = false
		}
		if opener.count == 0 {
			opener.active = false
		}
		if closer.count == 0 {
			closer.active = false
			closerIdx++
		}
	}

	// Compact nil and empty placeholder Text nodes strictly in out[outBottom:]
	// so earlier bracket/delimiter nodeIdx indices remain valid.
	if outBottom < 0 {
		outBottom = 0
	}
	if outBottom > len(out) {
		outBottom = len(out)
	}
	writeIdx := outBottom
	for k := outBottom; k < len(out); k++ {
		n := out[k]
		if n == nil {
			continue
		}
		if t, ok := n.(*ast.Text); ok && t.Value == "" {
			continue
		}
		out[writeIdx] = n
		writeIdx++
	}
	return out[:writeIdx]
}

func canMatchDelims(opener, closer *delimNode) bool {
	if opener.char != closer.char {
		return false
	}
	switch closer.char {
	case '~', '=':
		return opener.origCount == closer.origCount
	case '*', '_':
		// CommonMark rule of 3: if either can both open and close, sum of original
		// lengths cannot be a multiple of 3 unless both are multiples of 3.
		if (opener.canClose || closer.canOpen) && closer.origCount%3 != 0 && (opener.origCount+closer.origCount)%3 == 0 {
			return false
		}
		return true
	}
	return false
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// coalesceInlines removes nil/empty Text nodes and merges adjacent Text nodes.
func coalesceInlines(in []ast.Inline) []ast.Inline {
	if len(in) == 0 {
		return nil
	}
	out := make([]ast.Inline, 0, len(in))
	for _, n := range in {
		if n == nil {
			continue
		}
		if t, ok := n.(*ast.Text); ok {
			if t.Value == "" {
				continue
			}
			if len(out) > 0 {
				if prev, ok := out[len(out)-1].(*ast.Text); ok {
					prev.Value += t.Value
					prev.Span.End = t.Span.End
					continue
				}
			}
		}
		out = append(out, n)
	}
	return out
}
