package parser

import (
	"strconv"
	"strings"

	"ekesti.dev/etch-markdown/ast"
)

// srcLine represents one line of normalized Markdown source with its exact
// byte offsets in the full document.
type srcLine struct {
	text  string // line content excluding '\n'
	start int    // byte offset of text[0] in full document
	end   int    // byte offset after trailing '\n' (or end of text at EOF)
}

// pendingInline holds raw inline text to be parsed in Pass 2 after all link
// reference definitions and footnote definitions are collected.
type pendingInline struct {
	raw    string
	base   int
	segs   []lineOffsetSegment
	target *[]ast.Inline
}

// blockParserState tracks document-wide state across Pass 1 and Pass 2.
type blockParserState struct {
	opts          Options
	refs          map[string]*ast.LinkRef
	footnotes     map[string]*ast.FootnoteDef
	footnoteDefs  []string // labels in definition order
	footnoteOrder []string // labels in first-reference order, then remaining defs
	footnoteSeen  map[string]int
	pending       []pendingInline
	slugger       *ast.Slugger
	taskCounter   int
}

func parseDocument(src string, opts Options, slugger *ast.Slugger, baseOffset int, startTaskIdx int) *ast.Document {
	if slugger == nil {
		slugger = ast.NewSlugger()
	}
	doc := &ast.Document{
		Source: src,
	}
	offset := baseOffset
	var fm *ast.Frontmatter
	if opts.Frontmatter && baseOffset == 0 {
		fm, offset = parseFrontmatter(src)
		doc.Frontmatter = fm
	}

	lines := splitSrcLines(src, offset)
	st := &blockParserState{
		opts:         opts,
		refs:         make(map[string]*ast.LinkRef),
		footnotes:    make(map[string]*ast.FootnoteDef),
		footnoteSeen: make(map[string]int),
		slugger:      slugger,
		taskCounter:  startTaskIdx,
	}

	blocks := st.parseBlocks(lines, 0)

	// Pass 2: parse all inline spans with resolved refs and footnotes.
	st.resolveInlines(blocks)

	// Also resolve footnote bodies (may reference other footnotes).
	for _, label := range st.footnoteDefs {
		if fn := st.footnotes[label]; fn != nil {
			if _, ok := st.footnoteSeen[label]; !ok {
				st.footnoteOrder = append(st.footnoteOrder, label)
				st.footnoteSeen[label] = len(st.footnoteOrder)
				fn.Index = st.footnoteSeen[label]
			}
		}
	}

	// Assign Heading slugs and TaskIndex in strict document pre-order after inline parsing.
	ast.WalkBlocks(blocks, func(b ast.Block) bool {
		switch x := b.(type) {
		case *ast.Heading:
			x.Slug = st.slugger.Slug(ast.PlainText(x.Children))
		case *ast.ListItem:
			if x.Task {
				x.TaskIndex = st.taskCounter
				st.taskCounter++
			}
		}
		return true
	})

	doc.Blocks = blocks
	if len(blocks) > 0 {
		doc.BlockHashes = make([]uint64, len(blocks))
		for i, b := range blocks {
			doc.BlockHashes[i] = ast.HashBlock(b)
		}
	}
	if len(st.refs) > 0 {
		doc.References = st.refs
	}
	if len(st.footnotes) > 0 {
		doc.Footnotes = st.footnotes
		doc.FootnoteOrder = st.footnoteOrder
	}
	return doc
}

func (st *blockParserState) resolveInlines(_ []ast.Block) {
	onFootnote := func(label string) int {
		fn, ok := st.footnotes[label]
		if !ok || fn == nil {
			return 0
		}
		if idx, seen := st.footnoteSeen[label]; seen {
			return idx
		}
		st.footnoteOrder = append(st.footnoteOrder, label)
		idx := len(st.footnoteOrder)
		st.footnoteSeen[label] = idx
		fn.Index = idx
		return idx
	}
	for i := 0; i < len(st.pending); i++ {
		p := st.pending[i]
		ip := &inlineParser{
			src:           p.raw,
			base:          p.base,
			segs:          p.segs,
			opts:          st.opts,
			refs:          st.refs,
			footnotes:     st.footnotes,
			onFootnoteRef: onFootnote,
		}
		*p.target = ip.parse()
	}
}

func splitSrcLines(src string, startOffset int) []srcLine {
	if startOffset >= len(src) {
		return nil
	}
	var lines []srcLine
	pos := startOffset
	for pos < len(src) {
		nl := strings.IndexByte(src[pos:], '\n')
		if nl < 0 {
			lines = append(lines, srcLine{
				text:  src[pos:],
				start: pos,
				end:   len(src),
			})
			break
		}
		lines = append(lines, srcLine{
			text:  src[pos : pos+nl],
			start: pos,
			end:   pos + nl + 1,
		})
		pos = pos + nl + 1
	}
	return lines
}

// maxNestingDepth prevents stack overflow on pathologically nested input.
const maxNestingDepth = 64

func (st *blockParserState) parseBlocks(lines []srcLine, depth int) []ast.Block {
	if len(lines) == 0 || depth > maxNestingDepth {
		return nil
	}
	var blocks []ast.Block
	i := 0
	for i < len(lines) {
		line := lines[i]
		if isBlankLine(line.text) {
			i++
			continue
		}

		// 1. Indented code block (4+ columns indentation).
		if indentCols(line.text) >= 4 {
			cb, nextI := parseIndentedCodeBlock(lines, i)
			blocks = append(blocks, cb)
			i = nextI
			continue
		}

		// 2. ATX Heading.
		if lvl, content, contentOffset, ok := parseATXHeading(line); ok {
			h := &ast.Heading{
				Level: lvl,
				Span:  ast.Span{Start: line.start, End: line.end},
			}
			if content != "" {
				st.pending = append(st.pending, pendingInline{
					raw:    content,
					base:   contentOffset,
					target: &h.Children,
				})
			}
			blocks = append(blocks, h)
			i++
			continue
		}

		// 3. Fenced Code Block.
		if fenceChar, fenceLen, indent, info, ok := parseFenceOpen(line.text); ok {
			cb, nextI := parseFencedCodeBlock(lines, i, fenceChar, fenceLen, indent, info)
			blocks = append(blocks, cb)
			i = nextI
			continue
		}

		// 4. Display Math Block ($$...$$ or \[...\]).
		if st.opts.Math {
			if mb, nextI, ok := parseMathBlock(lines, i); ok {
				blocks = append(blocks, mb)
				i = nextI
				continue
			}
		}

		// 5. Thematic Break (---, ***, ___).
		if marker, ok := parseThematicBreak(line.text); ok {
			blocks = append(blocks, &ast.ThematicBreak{
				Marker: marker,
				Span:   ast.Span{Start: line.start, End: line.end},
			})
			i++
			continue
		}

		// 6. Blockquote / GitHub Callout.
		if isBlockquoteLine(line.text) {
			blk, nextI := st.parseBlockquote(lines, i, depth)
			blocks = append(blocks, blk)
			i = nextI
			continue
		}

		// 7. Footnote definition ([^label]: ...).
		if st.opts.Footnotes {
			if nextI, ok := st.parseFootnoteDef(lines, i, depth); ok {
				i = nextI
				continue
			}
		}

		// 8. HTML Block (rules 1..7).
		if rule := matchHTMLBlockStart(line.text, true); rule > 0 {
			hb, nextI := parseHTMLBlock(lines, i, rule)
			blocks = append(blocks, hb)
			i = nextI
			continue
		}

		// 9. List (unordered or ordered).
		if _, ok := parseListMarker(line.text, false); ok {
			lst, nextI := st.parseList(lines, i, depth)
			blocks = append(blocks, lst)
			i = nextI
			continue
		}

		// 10. GFM Pipe Table (header line + delimiter line).
		if st.opts.GFM && i+1 < len(lines) {
			if tbl, nextI, ok := st.parseTable(lines, i); ok {
				blocks = append(blocks, tbl)
				i = nextI
				continue
			}
		}

		// 11. Paragraph (with link ref defs, Setext headings, and definition lists).
		newBlocks, nextI := st.parseParagraphOrSpecial(lines, i, depth)
		blocks = append(blocks, newBlocks...)
		i = nextI
	}
	return blocks
}

func isBlankLine(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != ' ' && s[i] != '\t' {
			return false
		}
	}
	return true
}

// indentCols returns the column indentation of the first non-space/tab byte
// (tabs advance to the next multiple of 4).
func indentCols(s string) int {
	cols := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' {
			cols++
		} else if s[i] == '\t' {
			cols += 4 - (cols % 4)
		} else {
			break
		}
	}
	return cols
}

// skipIndent skips up to maxSpaces leading spaces (returning index and spaces skipped).
func skipLeadingSpaces(s string, maxSpaces int) (idx, spaces int) {
	for idx < len(s) && spaces < maxSpaces && s[idx] == ' ' {
		idx++
		spaces++
	}
	return idx, spaces
}

// stripColumns removes up to cols leading columns (handling tab expansion) from line.
func stripColumns(line srcLine, cols int) srcLine {
	col := 0
	i := 0
	for i < len(line.text) && col < cols {
		if line.text[i] == ' ' {
			col++
			i++
		} else if line.text[i] == '\t' {
			nextCol := col + (4 - (col % 4))
			if nextCol > cols {
				// Partial tab: expand remaining columns into spaces.
				rem := nextCol - cols
				return srcLine{
					text:  strings.Repeat(" ", rem) + line.text[i+1:],
					start: line.start + i + 1,
					end:   line.end,
				}
			}
			col = nextCol
			i++
		} else {
			break
		}
	}
	return srcLine{
		text:  line.text[i:],
		start: line.start + i,
		end:   line.end,
	}
}

func parseIndentedCodeBlock(lines []srcLine, start int) (*ast.CodeBlock, int) {
	i := start
	lastContent := start
	for i < len(lines) {
		if isBlankLine(lines[i].text) {
			i++
			continue
		}
		if indentCols(lines[i].text) >= 4 {
			lastContent = i
			i++
			continue
		}
		break
	}
	var b strings.Builder
	for k := start; k <= lastContent; k++ {
		stripped := stripColumns(lines[k], 4)
		b.WriteString(stripped.text)
		b.WriteByte('\n')
	}
	return &ast.CodeBlock{
		Code:   b.String(),
		Fenced: false,
		Span:   ast.Span{Start: lines[start].start, End: lines[lastContent].end},
	}, lastContent + 1
}

func parseATXHeading(line srcLine) (level int, content string, contentOffset int, ok bool) {
	idx, _ := skipLeadingSpaces(line.text, 3)
	if idx >= len(line.text) || line.text[idx] != '#' {
		return 0, "", 0, false
	}
	hashEnd := idx
	for hashEnd < len(line.text) && line.text[hashEnd] == '#' {
		hashEnd++
	}
	level = hashEnd - idx
	if level < 1 || level > 6 {
		return 0, "", 0, false
	}
	if hashEnd < len(line.text) && line.text[hashEnd] != ' ' && line.text[hashEnd] != '\t' {
		return 0, "", 0, false
	}
	restStart := hashEnd
	for restStart < len(line.text) && (line.text[restStart] == ' ' || line.text[restStart] == '\t') {
		restStart++
	}
	raw := line.text[restStart:]
	// Strip optional trailing whitespace and optional closing '#' sequence preceded by space/tab.
	trimmed := strings.TrimRight(raw, " \t")
	if len(trimmed) > 0 && trimmed[len(trimmed)-1] == '#' {
		k := len(trimmed)
		for k > 0 && trimmed[k-1] == '#' {
			k--
		}
		if k == 0 {
			trimmed = ""
		} else if trimmed[k-1] == ' ' || trimmed[k-1] == '\t' {
			trimmed = strings.TrimRight(trimmed[:k], " \t")
		}
	}
	return level, trimmed, line.start + restStart, true
}

func parseThematicBreak(s string) (byte, bool) {
	idx, _ := skipLeadingSpaces(s, 3)
	if idx >= len(s) {
		return 0, false
	}
	marker := s[idx]
	if marker != '-' && marker != '*' && marker != '_' {
		return 0, false
	}
	count := 0
	for i := idx; i < len(s); i++ {
		if s[i] == marker {
			count++
		} else if s[i] != ' ' && s[i] != '\t' {
			return 0, false
		}
	}
	return marker, count >= 3
}

func parseFenceOpen(s string) (fenceChar byte, fenceLen, indent int, info string, ok bool) {
	idx, spaces := skipLeadingSpaces(s, 3)
	if idx >= len(s) || (s[idx] != '`' && s[idx] != '~') {
		return 0, 0, 0, "", false
	}
	ch := s[idx]
	j := idx
	for j < len(s) && s[j] == ch {
		j++
	}
	n := j - idx
	if n < 3 {
		return 0, 0, 0, "", false
	}
	rest := strings.TrimSpace(s[j:])
	// CommonMark: backtick fence info strings cannot contain backticks.
	if ch == '`' && strings.ContainsRune(rest, '`') {
		return 0, 0, 0, "", false
	}
	return ch, n, spaces, unescapeString(rest), true
}

func isFenceClose(s string, fenceChar byte, fenceLen int) bool {
	idx, _ := skipLeadingSpaces(s, 3)
	if idx >= len(s) || s[idx] != fenceChar {
		return false
	}
	j := idx
	for j < len(s) && s[j] == fenceChar {
		j++
	}
	if j-idx < fenceLen {
		return false
	}
	return strings.Trim(s[j:], " \t") == ""
}

func parseFencedCodeBlock(lines []srcLine, start int, fenceChar byte, fenceLen, indent int, info string) (*ast.CodeBlock, int) {
	lang, meta := splitCodeInfo(info)
	var b strings.Builder
	i := start + 1
	endOffset := lines[start].end
	for i < len(lines) {
		if isFenceClose(lines[i].text, fenceChar, fenceLen) {
			endOffset = lines[i].end
			i++
			break
		}
		stripped := stripColumns(lines[i], indent)
		b.WriteString(stripped.text)
		b.WriteByte('\n')
		endOffset = lines[i].end
		i++
	}
	return &ast.CodeBlock{
		Lang:      lang,
		Info:      info,
		Meta:      meta,
		Code:      b.String(),
		Fenced:    true,
		FenceChar: fenceChar,
		FenceLen:  fenceLen,
		Span:      ast.Span{Start: lines[start].start, End: endOffset},
	}, i
}

func splitCodeInfo(info string) (lang, meta string) {
	info = strings.TrimSpace(info)
	if info == "" {
		return "", ""
	}
	for i := 0; i < len(info); i++ {
		if info[i] == ' ' || info[i] == '\t' {
			return info[:i], strings.TrimSpace(info[i+1:])
		}
	}
	return info, ""
}

// parseMathBlock parses display math blocks delimited by $$...$$ or \[...\].
func parseMathBlock(lines []srcLine, start int) (*ast.MathBlock, int, bool) {
	s := lines[start].text
	idx, _ := skipLeadingSpaces(s, 3)
	rest := s[idx:]

	// 1. $$ ... $$
	if strings.HasPrefix(rest, "$$") && !strings.HasPrefix(rest, "$$$") {
		after := rest[2:]
		trimmedAfter := strings.TrimSpace(after)
		// Single-line display math: $$ E = mc^2 $$
		if trimmedAfter != "" {
			if closeIdx := findUnescaped(after, "$$"); closeIdx >= 0 {
				trailing := strings.TrimSpace(after[closeIdx+2:])
				if trailing == "" {
					tex := strings.TrimSpace(after[:closeIdx])
					return &ast.MathBlock{
						Tex:       tex,
						Delimiter: "$$",
						Tag:       extractMathTag(tex),
						Span:      ast.Span{Start: lines[start].start, End: lines[start].end},
					}, start + 1, true
				}
				// Inline $$ followed by more prose on the same line -> let paragraph handle it.
				return nil, start, false
			}
		}
		// Multi-line $$ block.
		var body []string
		if trimmedAfter != "" {
			body = append(body, trimmedAfter)
		}
		i := start + 1
		endOffset := lines[start].end
		for i < len(lines) {
			lineTrim := strings.TrimSpace(lines[i].text)
			if lineTrim == "$$" {
				endOffset = lines[i].end
				i++
				break
			}
			if closeIdx := findUnescaped(lines[i].text, "$$"); closeIdx >= 0 && strings.TrimSpace(lines[i].text[closeIdx+2:]) == "" {
				before := strings.TrimSpace(lines[i].text[:closeIdx])
				if before != "" {
					body = append(body, before)
				}
				endOffset = lines[i].end
				i++
				break
			}
			body = append(body, lines[i].text)
			endOffset = lines[i].end
			i++
		}
		tex := strings.TrimSpace(strings.Join(body, "\n"))
		return &ast.MathBlock{
			Tex:       tex,
			Delimiter: "$$",
			Tag:       extractMathTag(tex),
			Span:      ast.Span{Start: lines[start].start, End: endOffset},
		}, i, true
	}

	// 2. \[ ... \]
	if strings.HasPrefix(rest, `\[`) {
		after := rest[2:]
		trimmedAfter := strings.TrimSpace(after)
		if closeIdx := findUnescaped(after, `\]`); closeIdx >= 0 {
			if strings.TrimSpace(after[closeIdx+2:]) == "" {
				tex := strings.TrimSpace(after[:closeIdx])
				return &ast.MathBlock{
					Tex:       tex,
					Delimiter: `\[`,
					Tag:       extractMathTag(tex),
					Span:      ast.Span{Start: lines[start].start, End: lines[start].end},
				}, start + 1, true
			}
			return nil, start, false
		}
		var body []string
		if trimmedAfter != "" {
			body = append(body, trimmedAfter)
		}
		i := start + 1
		endOffset := lines[start].end
		for i < len(lines) {
			lineTrim := strings.TrimSpace(lines[i].text)
			if lineTrim == `\]` {
				endOffset = lines[i].end
				i++
				break
			}
			if closeIdx := findUnescaped(lines[i].text, `\]`); closeIdx >= 0 && strings.TrimSpace(lines[i].text[closeIdx+2:]) == "" {
				before := strings.TrimSpace(lines[i].text[:closeIdx])
				if before != "" {
					body = append(body, before)
				}
				endOffset = lines[i].end
				i++
				break
			}
			body = append(body, lines[i].text)
			endOffset = lines[i].end
			i++
		}
		tex := strings.TrimSpace(strings.Join(body, "\n"))
		return &ast.MathBlock{
			Tex:       tex,
			Delimiter: `\[`,
			Tag:       extractMathTag(tex),
			Span:      ast.Span{Start: lines[start].start, End: endOffset},
		}, i, true
	}

	return nil, start, false
}

func findUnescaped(s, needle string) int {
	for i := 0; i+len(needle) <= len(s); i++ {
		if s[i] == '\\' && needle[0] != '\\' {
			i++
			continue
		}
		if s[i:i+len(needle)] == needle {
			// Ensure needle itself isn't preceded by an odd number of backslashes.
			bs := 0
			for k := i - 1; k >= 0 && s[k] == '\\'; k-- {
				bs++
			}
			if bs%2 == 0 {
				return i
			}
		}
	}
	return -1
}

// extractMathTag extracts the argument of \tag{...} if present.
func extractMathTag(tex string) string {
	idx := strings.Index(tex, `\tag{`)
	if idx < 0 {
		return ""
	}
	start := idx + len(`\tag{`)
	depth := 1
	for i := start; i < len(tex); i++ {
		if tex[i] == '\\' {
			i++
			continue
		}
		if tex[i] == '{' {
			depth++
		} else if tex[i] == '}' {
			depth--
			if depth == 0 {
				return strings.TrimSpace(tex[start:i])
			}
		}
	}
	return ""
}

func isBlockquoteLine(s string) bool {
	idx, _ := skipLeadingSpaces(s, 3)
	return idx < len(s) && s[idx] == '>'
}

func stripBlockquotePrefix(line srcLine) (srcLine, bool) {
	idx, _ := skipLeadingSpaces(line.text, 3)
	if idx >= len(line.text) || line.text[idx] != '>' {
		return line, false
	}
	after := idx + 1
	if after < len(line.text) {
		if line.text[after] == ' ' {
			after++
		} else if line.text[after] == '\t' {
			// Tab after '>' counts as 1 optional space + remaining tab columns.
			col := idx + 1
			tabWidth := 4 - (col % 4)
			rem := tabWidth - 1
			return srcLine{
				text:  strings.Repeat(" ", rem) + line.text[after+1:],
				start: line.start + after + 1,
				end:   line.end,
			}, true
		}
	}
	return srcLine{
		text:  line.text[after:],
		start: line.start + after,
		end:   line.end,
	}, true
}

func (st *blockParserState) parseBlockquote(lines []srcLine, start, depth int) (ast.Block, int) {
	var inner []srcLine
	i := start
	for i < len(lines) {
		if stripped, ok := stripBlockquotePrefix(lines[i]); ok {
			inner = append(inner, stripped)
			i++
			continue
		}
		// Lazy continuation: non-blank line that doesn't start a new block,
		// provided the previous inner line wasn't blank and wasn't a fenced/math/list interrupt.
		if !isBlankLine(lines[i].text) && len(inner) > 0 && !isBlankLine(inner[len(inner)-1].text) && !st.canInterruptParagraph(lines, i) {
			inner = append(inner, lines[i])
			i++
			continue
		}
		break
	}
	span := ast.Span{Start: lines[start].start, End: lines[i-1].end}

	// Check for GitHub Alert / Callout syntax: > [!NOTE|TIP|IMPORTANT|WARNING|CAUTION]
	if st.opts.Callouts && len(inner) > 0 {
		if kind, customTitle, consumedFirstLine, ok := parseCalloutHeader(inner[0].text); ok {
			var bodyLines []srcLine
			if consumedFirstLine {
				bodyLines = inner[1:]
			} else {
				bodyLines = inner
			}
			children := st.parseBlocks(bodyLines, depth+1)
			return &ast.Callout{
				Kind:   kind,
				Title:  customTitle,
				Blocks: children,
				Span:   span,
			}, i
		}
	}

	children := st.parseBlocks(inner, depth+1)
	return &ast.Blockquote{
		Blocks: children,
		Span:   span,
	}, i
}

// parseCalloutHeader checks whether the first line of a blockquote is a GitHub
// alert header like "[!NOTE]" or "[!TIP] Optional Title".
func parseCalloutHeader(line string) (kind ast.CalloutKind, title string, consumed bool, ok bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "[!") {
		return 0, "", false, false
	}
	closeIdx := strings.IndexByte(trimmed, ']')
	if closeIdx <= 2 {
		return 0, "", false, false
	}
	kw := trimmed[2:closeIdx]
	k, valid := ast.ParseCalloutKind(kw)
	if !valid {
		return 0, "", false, false
	}
	rest := strings.TrimSpace(trimmed[closeIdx+1:])
	return k, rest, true, true
}

// parseFootnoteDef parses `[^label]: content` with optional 4-space indented continuation lines.
func (st *blockParserState) parseFootnoteDef(lines []srcLine, start, depth int) (int, bool) {
	line := lines[start]
	idx, _ := skipLeadingSpaces(line.text, 3)
	rest := line.text[idx:]
	if !strings.HasPrefix(rest, "[^") {
		return start, false
	}
	closeIdx := strings.Index(rest, "]:")
	if closeIdx <= 2 {
		return start, false
	}
	label := rest[2:closeIdx]
	if label == "" || strings.ContainsAny(label, " \t\n[^]") {
		return start, false
	}

	after := idx + closeIdx + 2
	if after < len(line.text) && (line.text[after] == ' ' || line.text[after] == '\t') {
		after++
	}
	var body []srcLine
	firstText := line.text[after:]
	if !isBlankLine(firstText) {
		body = append(body, srcLine{
			text:  firstText,
			start: line.start + after,
			end:   line.end,
		})
	}

	i := start + 1
	lastContent := start
	for i < len(lines) {
		if isBlankLine(lines[i].text) {
			// Include blank lines only if followed by an indented continuation line.
			j := i
			for j < len(lines) && isBlankLine(lines[j].text) {
				j++
			}
			if j < len(lines) && indentCols(lines[j].text) >= 4 {
				for k := i; k < j; k++ {
					body = append(body, srcLine{text: "", start: lines[k].start, end: lines[k].end})
				}
				i = j
				continue
			}
			break
		}
		if indentCols(lines[i].text) >= 4 {
			body = append(body, stripColumns(lines[i], 4))
			lastContent = i
			i++
			continue
		}
		// Lazy single-line continuation immediately after first line without blank line.
		if len(body) > 0 && !isBlankLine(body[len(body)-1].text) && !st.canInterruptParagraph(lines, i) && !strings.HasPrefix(strings.TrimLeft(lines[i].text, " "), "[^") {
			body = append(body, lines[i])
			lastContent = i
			i++
			continue
		}
		break
	}

	fn := &ast.FootnoteDef{
		Label:  label,
		Blocks: st.parseBlocks(body, depth+1),
		Span:   ast.Span{Start: lines[start].start, End: lines[lastContent].end},
	}
	if _, exists := st.footnotes[label]; !exists {
		st.footnotes[label] = fn
		st.footnoteDefs = append(st.footnoteDefs, label)
	}
	return lastContent + 1, true
}

// listMarkerInfo describes a parsed list item marker.
type listMarkerInfo struct {
	ordered    bool
	start      int
	delimiter  byte
	indent     int // leading spaces before marker
	contentCol int // column where item content begins
	afterIdx   int // byte index into line.text where content starts
	blankRest  bool
}

func parseListMarker(s string, interruptingParagraph bool) (listMarkerInfo, bool) {
	idx, spaces := skipLeadingSpaces(s, 3)
	if idx >= len(s) {
		return listMarkerInfo{}, false
	}
	// Thematic break takes precedence over list markers.
	if _, isHR := parseThematicBreak(s); isHR {
		return listMarkerInfo{}, false
	}

	var info listMarkerInfo
	info.indent = spaces
	ch := s[idx]
	markerEnd := idx
	if ch == '-' || ch == '+' || ch == '*' {
		info.ordered = false
		info.delimiter = ch
		markerEnd = idx + 1
	} else if isASCIIDigit(ch) {
		j := idx
		for j < len(s) && isASCIIDigit(s[j]) && j-idx < 9 {
			j++
		}
		if j >= len(s) || (s[j] != '.' && s[j] != ')') {
			return listMarkerInfo{}, false
		}
		num, err := strconv.Atoi(s[idx:j])
		if err != nil {
			return listMarkerInfo{}, false
		}
		if interruptingParagraph && num != 1 {
			return listMarkerInfo{}, false
		}
		info.ordered = true
		info.start = num
		info.delimiter = s[j]
		markerEnd = j + 1
	} else {
		return listMarkerInfo{}, false
	}

	// Marker must be followed by EOL or at least one space/tab.
	if markerEnd == len(s) {
		if interruptingParagraph {
			return listMarkerInfo{}, false
		}
		info.contentCol = markerEnd + 1
		info.afterIdx = markerEnd
		info.blankRest = true
		return info, true
	}
	if s[markerEnd] != ' ' && s[markerEnd] != '\t' {
		return listMarkerInfo{}, false
	}

	// Measure spaces after marker.
	rest := s[markerEnd:]
	if isBlankLine(rest) {
		if interruptingParagraph {
			return listMarkerInfo{}, false
		}
		info.contentCol = markerEnd + 1
		info.afterIdx = len(s)
		info.blankRest = true
		return info, true
	}

	// Compute column width of marker + whitespace after marker.
	col := spaces + (markerEnd - idx)
	j := markerEnd
	spaceCols := 0
	for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
		if s[j] == ' ' {
			col++
			spaceCols++
		} else {
			adv := 4 - (col % 4)
			col += adv
			spaceCols += adv
		}
		j++
	}
	// CommonMark: if 5+ spaces follow marker, content begins after 1 space (indented code block).
	if spaceCols >= 5 {
		info.contentCol = spaces + (markerEnd - idx) + 1
		info.afterIdx = markerEnd + 1
	} else {
		info.contentCol = col
		info.afterIdx = j
	}
	return info, true
}

func (st *blockParserState) parseList(lines []srcLine, start, depth int) (*ast.List, int) {
	firstMarker, _ := parseListMarker(lines[start].text, false)
	list := &ast.List{
		Ordered:   firstMarker.ordered,
		Start:     1,
		Delimiter: firstMarker.delimiter,
		Tight:     true,
	}
	if firstMarker.ordered {
		list.Start = firstMarker.start
	}

	i := start
	endOffset := lines[start].end
	sawBlankBetweenItems := false

	for i < len(lines) {
		m, ok := parseListMarker(lines[i].text, false)
		if !ok || m.ordered != list.Ordered || m.delimiter != list.Delimiter {
			break
		}
		if sawBlankBetweenItems {
			list.Tight = false
		}

		// Collect lines belonging to this list item.
		var itemLines []srcLine
		itemStart := lines[i].start
		itemEnd := lines[i].end
		if !m.blankRest {
			firstText := lines[i].text[m.afterIdx:]
			itemLines = append(itemLines, srcLine{
				text:  firstText,
				start: lines[i].start + m.afterIdx,
				end:   lines[i].end,
			})
		} else {
			itemLines = append(itemLines, srcLine{
				text:  "",
				start: lines[i].end,
				end:   lines[i].end,
			})
		}
		i++

		trailingBlanks := 0
		itemHasInternalBlank := false
		for i < len(lines) {
			if isBlankLine(lines[i].text) {
				trailingBlanks++
				itemLines = append(itemLines, srcLine{text: "", start: lines[i].start, end: lines[i].end})
				i++
				continue
			}
			// Check if indented enough to belong to this list item.
			cols := indentCols(lines[i].text)
			if cols >= m.contentCol {
				if trailingBlanks > 0 && len(itemLines) > trailingBlanks {
					itemHasInternalBlank = true
				}
				trailingBlanks = 0
				itemLines = append(itemLines, stripColumns(lines[i], m.contentCol))
				itemEnd = lines[i].end
				i++
				continue
			}
			// If we saw a blank line and the next line isn't indented, this item ended.
			if trailingBlanks > 0 {
				break
			}
			// Check if this starts a new sibling list item or interrupts.
			if _, isNextMarker := parseListMarker(lines[i].text, false); isNextMarker {
				break
			}
			if st.canInterruptParagraph(lines, i) {
				break
			}
			// Lazy continuation line of the current item's paragraph.
			if len(itemLines) > 0 && !isBlankLine(itemLines[len(itemLines)-1].text) {
				itemLines = append(itemLines, lines[i])
				itemEnd = lines[i].end
				i++
				continue
			}
			break
		}

		// Trim trailing blank lines from itemLines; if there were any, they separate items.
		for len(itemLines) > 0 && isBlankLine(itemLines[len(itemLines)-1].text) {
			itemLines = itemLines[:len(itemLines)-1]
		}
		if itemHasInternalBlank {
			list.Tight = false
		}
		sawBlankBetweenItems = trailingBlanks > 0

		itemBlocks := st.parseBlocks(itemLines, depth+1)
		item := &ast.ListItem{
			TaskIndex: -1,
			Blocks:    itemBlocks,
			Span:      ast.Span{Start: itemStart, End: itemEnd},
		}

		// GFM Task List detection on the item's first paragraph.
		// TaskIndex is assigned in strict document pre-order during Pass 2.
		if st.opts.GFM && len(item.Blocks) > 0 {
			st.applyTaskCheckbox(item)
		}

		list.Items = append(list.Items, item)
		endOffset = itemEnd
	}

	list.Span = ast.Span{Start: lines[start].start, End: endOffset}
	return list, i
}

// applyTaskCheckbox inspects the first paragraph of item (and its pending inline entry)
// for a GFM task checkbox prefix ("[ ] ", "[x] ", "[X] ").
func (st *blockParserState) applyTaskCheckbox(item *ast.ListItem) bool {
	p, ok := item.Blocks[0].(*ast.Paragraph)
	if !ok {
		return false
	}
	for k := len(st.pending) - 1; k >= 0; k-- {
		if st.pending[k].target == &p.Children {
			raw := st.pending[k].raw
			if len(raw) >= 3 && raw[0] == '[' && (raw[1] == ' ' || raw[1] == 'x' || raw[1] == 'X') && raw[2] == ']' {
				if len(raw) == 3 || raw[3] == ' ' || raw[3] == '\t' || raw[3] == '\n' {
					item.Task = true
					item.Checked = raw[1] == 'x' || raw[1] == 'X'
					skip := 3
					if skip < len(raw) && (raw[skip] == ' ' || raw[skip] == '\t') {
						skip++
					}
					st.pending[k].raw = raw[skip:]
					st.pending[k].base += skip
					if len(st.pending[k].segs) > 0 {
						st.pending[k].segs[0].srcStart += skip
						for m := 1; m < len(st.pending[k].segs); m++ {
							st.pending[k].segs[m].rawStart -= skip
						}
					}
					return true
				}
			}
			return false
		}
	}
	return false
}

// parseTable parses a GFM pipe table starting at lines[start] (header) and lines[start+1] (delimiter).
func (st *blockParserState) parseTable(lines []srcLine, start int) (*ast.Table, int, bool) {
	if start+1 >= len(lines) {
		return nil, start, false
	}
	aligns, ok := parseTableDelimiterRow(lines[start+1].text)
	if !ok {
		return nil, start, false
	}
	headerCells := splitTableRow(lines[start])
	if len(headerCells) != len(aligns) {
		return nil, start, false
	}

	tbl := &ast.Table{
		Aligns: aligns,
		Header: ast.TableRow{
			Cells: make([]ast.TableCell, len(aligns)),
			Span:  ast.Span{Start: lines[start].start, End: lines[start].end},
		},
	}
	for c, cell := range headerCells {
		tbl.Header.Cells[c] = ast.TableCell{
			Align: aligns[c],
			Span:  ast.Span{Start: cell.start, End: cell.end},
		}
		if cell.text != "" {
			st.pending = append(st.pending, pendingInline{
				raw:    cell.text,
				base:   cell.start,
				target: &tbl.Header.Cells[c].Children,
			})
		}
	}

	i := start + 2
	endOffset := lines[start+1].end
	for i < len(lines) {
		if isBlankLine(lines[i].text) {
			break
		}
		// Block-level constructs terminate a table.
		if st.canInterruptTable(lines, i) {
			break
		}
		rawCells := splitTableRow(lines[i])
		row := ast.TableRow{
			Cells: make([]ast.TableCell, len(aligns)),
			Span:  ast.Span{Start: lines[i].start, End: lines[i].end},
		}
		for c := 0; c < len(aligns); c++ {
			row.Cells[c].Align = aligns[c]
			if c < len(rawCells) {
				row.Cells[c].Span = ast.Span{Start: rawCells[c].start, End: rawCells[c].end}
				if rawCells[c].text != "" {
					st.pending = append(st.pending, pendingInline{
						raw:    rawCells[c].text,
						base:   rawCells[c].start,
						target: &row.Cells[c].Children,
					})
				}
			}
		}
		tbl.Rows = append(tbl.Rows, row)
		endOffset = lines[i].end
		i++
	}
	tbl.Span = ast.Span{Start: lines[start].start, End: endOffset}
	return tbl, i, true
}

func parseTableDelimiterRow(s string) ([]ast.Alignment, bool) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || !strings.ContainsRune(trimmed, '-') {
		return nil, false
	}
	// Must contain only |, -, :, space, tab.
	for i := 0; i < len(trimmed); i++ {
		switch trimmed[i] {
		case '|', '-', ':', ' ', '\t':
		default:
			return nil, false
		}
	}
	if !strings.ContainsRune(trimmed, '|') {
		// Single-column delimiter without pipes is valid only if it's not a thematic break / setext?
		// GFM requires at least one pipe in header or delimiter; requiring a pipe avoids ambiguity with Setext `---`.
		return nil, false
	}
	inner := trimmed
	inner = strings.TrimPrefix(inner, "|")
	inner = strings.TrimSuffix(inner, "|")
	parts := strings.Split(inner, "|")
	if len(parts) == 0 {
		return nil, false
	}
	aligns := make([]ast.Alignment, 0, len(parts))
	for _, p := range parts {
		cell := strings.TrimSpace(p)
		if len(cell) == 0 {
			return nil, false
		}
		leftColon := strings.HasPrefix(cell, ":")
		rightColon := strings.HasSuffix(cell, ":")
		dashes := cell
		if leftColon {
			dashes = dashes[1:]
		}
		if rightColon && len(dashes) > 0 {
			dashes = dashes[:len(dashes)-1]
		}
		if len(dashes) == 0 {
			return nil, false
		}
		for k := 0; k < len(dashes); k++ {
			if dashes[k] != '-' {
				return nil, false
			}
		}
		var a ast.Alignment
		switch {
		case leftColon && rightColon:
			a = ast.AlignCenter
		case leftColon:
			a = ast.AlignLeft
		case rightColon:
			a = ast.AlignRight
		default:
			a = ast.AlignNone
		}
		aligns = append(aligns, a)
	}
	return aligns, len(aligns) > 0
}

type tableCellSlice struct {
	text  string
	start int
	end   int
}

// splitTableRow splits a GFM table row respecting escaped pipes \| and backtick code spans.
func splitTableRow(line srcLine) []tableCellSlice {
	s := line.text
	lo := 0
	hi := len(s)
	for lo < hi && (s[lo] == ' ' || s[lo] == '\t') {
		lo++
	}
	for hi > lo && (s[hi-1] == ' ' || s[hi-1] == '\t') {
		hi--
	}
	if lo < hi && s[lo] == '|' {
		lo++
	}
	if hi > lo && s[hi-1] == '|' {
		// Ensure trailing pipe is not escaped.
		bs := 0
		for k := hi - 2; k >= lo && s[k] == '\\'; k-- {
			bs++
		}
		if bs%2 == 0 {
			hi--
		}
	}

	var cells []tableCellSlice
	cellStart := lo
	inCode := 0
	for i := lo; i < hi; i++ {
		if s[i] == '\\' && inCode == 0 && i+1 < hi {
			i++
			continue
		}
		if s[i] == '`' {
			j := i
			for j < hi && s[j] == '`' {
				j++
			}
			run := j - i
			if inCode == 0 {
				inCode = run
			} else if inCode == run {
				inCode = 0
			}
			i = j - 1
			continue
		}
		if s[i] == '|' && inCode == 0 {
			cells = append(cells, makeTableCell(line.start, s, cellStart, i))
			cellStart = i + 1
		}
	}
	cells = append(cells, makeTableCell(line.start, s, cellStart, hi))
	return cells
}

func makeTableCell(lineStart int, s string, lo, hi int) tableCellSlice {
	for lo < hi && (s[lo] == ' ' || s[lo] == '\t') {
		lo++
	}
	for hi > lo && (s[hi-1] == ' ' || s[hi-1] == '\t') {
		hi--
	}
	raw := s[lo:hi]
	// GFM: unescape \| inside table cells before inline parsing.
	if strings.Contains(raw, `\|`) {
		raw = strings.ReplaceAll(raw, `\|`, "|")
	}
	return tableCellSlice{
		text:  raw,
		start: lineStart + lo,
		end:   lineStart + hi,
	}
}

func (st *blockParserState) canInterruptTable(lines []srcLine, i int) bool {
	s := lines[i].text
	if _, _, _, ok := parseATXHeading(lines[i]); ok {
		return true
	}
	if _, _, _, _, ok := parseFenceOpen(s); ok {
		return true
	}
	if _, ok := parseThematicBreak(s); ok {
		return true
	}
	if isBlockquoteLine(s) {
		return true
	}
	if st.opts.Math {
		idx, _ := skipLeadingSpaces(s, 3)
		if strings.HasPrefix(s[idx:], "$$") || strings.HasPrefix(s[idx:], `\[`) {
			return true
		}
	}
	if matchHTMLBlockStart(s, false) > 0 {
		return true
	}
	if _, ok := parseListMarker(s, true); ok {
		return true
	}
	return false
}

func (st *blockParserState) canInterruptParagraph(lines []srcLine, i int) bool {
	s := lines[i].text
	if _, _, _, ok := parseATXHeading(lines[i]); ok {
		return true
	}
	if _, _, _, _, ok := parseFenceOpen(s); ok {
		return true
	}
	if _, ok := parseThematicBreak(s); ok {
		return true
	}
	if isBlockquoteLine(s) {
		return true
	}
	if st.opts.Math {
		idx, _ := skipLeadingSpaces(s, 3)
		if strings.HasPrefix(s[idx:], "$$") || strings.HasPrefix(s[idx:], `\[`) {
			return true
		}
	}
	if matchHTMLBlockStart(s, false) > 0 {
		return true
	}
	if _, ok := parseListMarker(s, true); ok {
		return true
	}
	if st.opts.Footnotes {
		idx, _ := skipLeadingSpaces(s, 3)
		if strings.HasPrefix(s[idx:], "[^") && strings.Contains(s[idx:], "]:") {
			return true
		}
	}
	return false
}

// parseParagraphOrSpecial handles link reference definitions, Setext headings,
// definition lists, and regular paragraphs.
func (st *blockParserState) parseParagraphOrSpecial(lines []srcLine, start, depth int) ([]ast.Block, int) {
	// Accumulate paragraph lines until blank line, Setext underline, table, deflist, or interruption.
	var paraLines []srcLine
	i := start
	for i < len(lines) {
		if isBlankLine(lines[i].text) {
			break
		}
		if len(paraLines) > 0 {
			// Check Setext heading underline (=== or ---).
			if lvl, ok := parseSetextUnderline(lines[i].text); ok {
				// First consume any leading link reference definitions!
				remLines := st.consumeLinkRefDefs(paraLines)
				if len(remLines) > 0 {
					h := st.buildSetextHeading(remLines, lvl, lines[i].end)
					return []ast.Block{h}, i + 1
				}
				// All preceding lines were link ref defs, so '---' is a thematic break!
				return nil, i
			}
			// Check Definition List (: definition).
			if st.opts.DefinitionLists && isDefinitionLine(lines[i].text) {
				remLines := st.consumeLinkRefDefs(paraLines)
				if len(remLines) > 0 {
					dl, nextI := st.parseDefinitionList(remLines, lines, i, depth)
					return []ast.Block{dl}, nextI
				}
			}
			// Check GFM Table starting at lines[i].
			if st.opts.GFM && i+1 < len(lines) {
				if _, ok := parseTableDelimiterRow(lines[i+1].text); ok {
					break
				}
			}
			if st.canInterruptParagraph(lines, i) {
				break
			}
		}
		paraLines = append(paraLines, lines[i])
		i++
	}

	// Check Definition List separated by a single blank line (Term\n\n: Def).
	if st.opts.DefinitionLists && len(paraLines) > 0 && i < len(lines) && isBlankLine(lines[i].text) {
		if i+1 < len(lines) && isDefinitionLine(lines[i+1].text) {
			remLines := st.consumeLinkRefDefs(paraLines)
			if len(remLines) > 0 {
				dl, nextI := st.parseDefinitionList(remLines, lines, i+1, depth)
				return []ast.Block{dl}, nextI
			}
		}
	}

	remLines := st.consumeLinkRefDefs(paraLines)
	if len(remLines) == 0 {
		return nil, i
	}
	p := st.buildParagraph(remLines)
	return []ast.Block{p}, i
}

func parseSetextUnderline(s string) (int, bool) {
	idx, _ := skipLeadingSpaces(s, 3)
	if idx >= len(s) || (s[idx] != '=' && s[idx] != '-') {
		return 0, false
	}
	ch := s[idx]
	j := idx
	for j < len(s) && s[j] == ch {
		j++
	}
	if strings.Trim(s[j:], " \t") != "" {
		return 0, false
	}
	if ch == '=' {
		return 1, true
	}
	return 2, true
}

func (st *blockParserState) buildSetextHeading(lines []srcLine, level, endOffset int) *ast.Heading {
	raw, base, segs := joinParagraphLines(lines)
	h := &ast.Heading{
		Level:  level,
		Setext: true,
		Span:   ast.Span{Start: lines[0].start, End: endOffset},
	}
	if raw != "" {
		st.pending = append(st.pending, pendingInline{
			raw:    raw,
			base:   base,
			segs:   segs,
			target: &h.Children,
		})
	}
	return h
}

func (st *blockParserState) buildParagraph(lines []srcLine) *ast.Paragraph {
	raw, base, segs := joinParagraphLines(lines)
	p := &ast.Paragraph{
		Span: ast.Span{Start: lines[0].start, End: lines[len(lines)-1].end},
	}
	if raw != "" {
		st.pending = append(st.pending, pendingInline{
			raw:    raw,
			base:   base,
			segs:   segs,
			target: &p.Children,
		})
	}
	return p
}

func joinParagraphLines(lines []srcLine) (string, int, []lineOffsetSegment) {
	if len(lines) == 0 {
		return "", 0, nil
	}
	firstTrim := strings.TrimLeft(lines[0].text, " \t")
	leading := len(lines[0].text) - len(firstTrim)
	base := lines[0].start + leading
	if len(lines) == 1 {
		return strings.TrimRight(firstTrim, " \t"), base, nil
	}
	segs := make([]lineOffsetSegment, 0, len(lines))
	segs = append(segs, lineOffsetSegment{rawStart: 0, srcStart: base})
	var b strings.Builder
	b.WriteString(firstTrim)
	for k := 1; k < len(lines); k++ {
		b.WriteByte('\n')
		rawStart := b.Len()
		trimmedLeft := strings.TrimLeft(lines[k].text, " \t")
		leadK := len(lines[k].text) - len(trimmedLeft)
		segs = append(segs, lineOffsetSegment{rawStart: rawStart, srcStart: lines[k].start + leadK})
		if k == len(lines)-1 {
			b.WriteString(strings.TrimRight(trimmedLeft, " \t"))
		} else {
			b.WriteString(trimmedLeft)
		}
	}
	return b.String(), base, segs
}

// consumeLinkRefDefs consumes zero or more CommonMark link reference definitions
// from the beginning of lines and registers them into st.refs.
func (st *blockParserState) consumeLinkRefDefs(lines []srcLine) []srcLine {
	if len(lines) == 0 {
		return lines
	}
	// Join lines with '\n' so multi-line reference definitions parse cleanly.
	var b strings.Builder
	lineStarts := make([]int, len(lines))
	for idx, l := range lines {
		lineStarts[idx] = b.Len()
		b.WriteString(l.text)
		b.WriteByte('\n')
	}
	joined := b.String()
	pos := 0
	consumedLines := 0

	for pos < len(joined) {
		ref, nextPos, ok := parseOneLinkRefDef(joined, pos, lines[0].start)
		if !ok {
			break
		}
		if _, exists := st.refs[ref.Label]; !exists {
			st.refs[ref.Label] = ref
		}
		pos = nextPos
		for consumedLines < len(lines) && lineStarts[consumedLines] < pos {
			consumedLines++
		}
	}
	if consumedLines == 0 {
		return lines
	}
	if consumedLines >= len(lines) {
		return nil
	}
	return lines[consumedLines:]
}

func parseOneLinkRefDef(s string, pos, baseOffset int) (*ast.LinkRef, int, bool) {
	i := pos
	spaces := 0
	for i < len(s) && spaces < 3 && s[i] == ' ' {
		i++
		spaces++
	}
	if i >= len(s) || s[i] != '[' {
		return nil, pos, false
	}
	// Don't mistake a footnote definition [^label]: for a link ref def.
	if i+1 < len(s) && s[i+1] == '^' {
		return nil, pos, false
	}
	rawLabel, nextI, ok := parseBracketLabel(s, i)
	if !ok {
		return nil, pos, false
	}
	label := normalizeRefLabel(rawLabel)
	if label == "" || nextI >= len(s) || s[nextI] != ':' {
		return nil, pos, false
	}
	j := nextI + 1
	// Optional spaces/tabs and at most one newline.
	j = skipInlineSpaces(s, j)
	if j < len(s) && s[j] == '\n' {
		j++
		j = skipInlineSpaces(s, j)
	}
	dest, nextJ, ok := parseLinkDestination(s, j)
	if !ok {
		return nil, pos, false
	}
	j = nextJ
	// Optional title on same line or next line.
	afterDest := j
	ws := skipInlineSpaces(s, j)
	hasNewline := false
	if ws < len(s) && s[ws] == '\n' {
		hasNewline = true
		ws++
		ws = skipInlineSpaces(s, ws)
	}

	title := ""
	endPos := -1
	if ws > afterDest && ws < len(s) && (s[ws] == '"' || s[ws] == '\'' || s[ws] == '(') {
		if t, afterTitle, ok := parseLinkTitle(s, ws); ok {
			afterTitleWS := skipInlineSpaces(s, afterTitle)
			if afterTitleWS >= len(s) || s[afterTitleWS] == '\n' {
				title = t
				if afterTitleWS < len(s) && s[afterTitleWS] == '\n' {
					endPos = afterTitleWS + 1
				} else {
					endPos = afterTitleWS
				}
			}
		}
	}
	if endPos < 0 {
		// No valid title; verify nothing else on destination line.
		eol := skipInlineSpaces(s, afterDest)
		if eol < len(s) && s[eol] == '\n' {
			endPos = eol + 1
		} else if eol >= len(s) {
			endPos = eol
		} else if !hasNewline {
			return nil, pos, false
		}
	}
	if endPos < 0 {
		return nil, pos, false
	}
	return &ast.LinkRef{
		Label: label,
		Dest:  dest,
		Title: title,
		Span:  ast.Span{Start: baseOffset + pos, End: baseOffset + endPos},
	}, endPos, true
}

func skipInlineSpaces(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

func isDefinitionLine(s string) bool {
	idx, _ := skipLeadingSpaces(s, 3)
	return idx+1 < len(s) && s[idx] == ':' && (s[idx+1] == ' ' || s[idx+1] == '\t')
}

func (st *blockParserState) parseDefinitionList(termLines []srcLine, lines []srcLine, defStart, depth int) (*ast.DefinitionList, int) {
	dl := &ast.DefinitionList{}
	curTermLines := termLines
	i := defStart

	for {
		item := ast.DefinitionItem{
			Span: ast.Span{Start: curTermLines[0].start},
		}
		itemStart := curTermLines[0].start
		var defs [][]ast.Block
		itemEnd := lines[i].end

		for i < len(lines) && isDefinitionLine(lines[i].text) {
			idx, _ := skipLeadingSpaces(lines[i].text, 3)
			after := idx + 1
			for after < len(lines[i].text) && (lines[i].text[after] == ' ' || lines[i].text[after] == '\t') {
				after++
			}
			var defLines []srcLine
			defLines = append(defLines, srcLine{
				text:  lines[i].text[after:],
				start: lines[i].start + after,
				end:   lines[i].end,
			})
			itemEnd = lines[i].end
			i++
			for i < len(lines) {
				if isBlankLine(lines[i].text) {
					j := i
					for j < len(lines) && isBlankLine(lines[j].text) {
						j++
					}
					if j < len(lines) && indentCols(lines[j].text) >= 4 {
						for k := i; k < j; k++ {
							defLines = append(defLines, srcLine{text: "", start: lines[k].start, end: lines[k].end})
						}
						i = j
						continue
					}
					break
				}
				if isDefinitionLine(lines[i].text) {
					break
				}
				if indentCols(lines[i].text) >= 4 {
					defLines = append(defLines, stripColumns(lines[i], 4))
					itemEnd = lines[i].end
					i++
					continue
				}
				if !st.canInterruptParagraph(lines, i) {
					defLines = append(defLines, lines[i])
					itemEnd = lines[i].end
					i++
					continue
				}
				break
			}
			defs = append(defs, st.parseBlocks(defLines, depth+1))
			// Skip optional single blank line before another ': ' definition for the same term.
			if i < len(lines) && isBlankLine(lines[i].text) && i+1 < len(lines) && isDefinitionLine(lines[i+1].text) {
				i++
			}
		}

		item.Definitions = defs
		item.Span = ast.Span{Start: itemStart, End: itemEnd}
		dl.Items = append(dl.Items, item)

		// Check if another term + definition follows immediately (with optional blank line).
		nextTermIdx := i
		if nextTermIdx < len(lines) && isBlankLine(lines[nextTermIdx].text) {
			nextTermIdx++
		}
		if nextTermIdx+1 < len(lines) && !isBlankLine(lines[nextTermIdx].text) && !st.canInterruptParagraph(lines, nextTermIdx) {
			if isDefinitionLine(lines[nextTermIdx+1].text) {
				curTermLines = []srcLine{lines[nextTermIdx]}
				i = nextTermIdx + 1
				continue
			}
		}
		break
	}

	// Register pending inlines for each item's Term safely after dl.Items is finalized.
	// Re-derive each item's raw term slice from lines via Span.
	dl.Span = ast.Span{Start: dl.Items[0].Span.Start, End: dl.Items[len(dl.Items)-1].Span.End}
	for idx := range dl.Items {
		// Find lines belonging to this item's term.
		if idx == 0 {
			raw, base, segs := joinParagraphLines(termLines)
			if raw != "" {
				st.pending = append(st.pending, pendingInline{
					raw:    raw,
					base:   base,
					segs:   segs,
					target: &dl.Items[idx].Term,
				})
			}
		} else {
			// Single-line subsequent term at dl.Items[idx].Span.Start.
			for k := defStart; k < len(lines); k++ {
				if lines[k].start == dl.Items[idx].Span.Start {
					raw, base, segs := joinParagraphLines([]srcLine{lines[k]})
					if raw != "" {
						st.pending = append(st.pending, pendingInline{
							raw:    raw,
							base:   base,
							segs:   segs,
							target: &dl.Items[idx].Term,
						})
					}
					break
				}
			}
		}
	}

	return dl, i
}

// HTML block rules 1..7 per CommonMark specification section 4.6.
var htmlBlockRule6Tags = map[string]bool{
	"address": true, "article": true, "aside": true, "base": true, "basefont": true,
	"blockquote": true, "body": true, "caption": true, "center": true, "col": true,
	"colgroup": true, "dd": true, "details": true, "dialog": true, "dir": true,
	"div": true, "dl": true, "dt": true, "fieldset": true, "figcaption": true,
	"figure": true, "footer": true, "form": true, "frame": true, "frameset": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"head": true, "header": true, "hr": true, "html": true, "iframe": true,
	"legend": true, "li": true, "link": true, "main": true, "menu": true,
	"menuitem": true, "nav": true, "noframes": true, "ol": true, "optgroup": true,
	"option": true, "p": true, "param": true, "search": true, "section": true,
	"summary": true, "table": true, "tbody": true, "td": true, "tfoot": true,
	"th": true, "thead": true, "title": true, "tr": true, "track": true, "ul": true,
}

func matchHTMLBlockStart(s string, allowRule7 bool) int {
	idx, _ := skipLeadingSpaces(s, 3)
	rest := s[idx:]
	if len(rest) < 2 || rest[0] != '<' {
		return 0
	}
	if strings.HasPrefix(rest, "<!--") {
		return 2
	}
	if strings.HasPrefix(rest, "<?") {
		return 3
	}
	if strings.HasPrefix(rest, "<![CDATA[") {
		return 5
	}
	if len(rest) >= 3 && rest[1] == '!' && isASCIILetter(rest[2]) {
		return 4
	}

	// Extract tag name (optional '/').
	j := 1
	isClose := false
	if rest[j] == '/' {
		isClose = true
		j++
	}
	tagStart := j
	for j < len(rest) && (isASCIILetter(rest[j]) || isASCIIDigit(rest[j]) || rest[j] == '-') {
		j++
	}
	if j == tagStart {
		return 0
	}
	tag := strings.ToLower(rest[tagStart:j])

	// Rule 1: <pre, <script, <style, <textarea (open tag only).
	if !isClose && (tag == "pre" || tag == "script" || tag == "style" || tag == "textarea") {
		if j == len(rest) || rest[j] == ' ' || rest[j] == '\t' || rest[j] == '>' {
			return 1
		}
	}
	// Rule 6: standard block tag.
	if htmlBlockRule6Tags[tag] {
		if j == len(rest) || rest[j] == ' ' || rest[j] == '\t' || rest[j] == '>' ||
			(rest[j] == '/' && j+1 < len(rest) && rest[j+1] == '>') {
			return 6
		}
	}
	// Rule 7: complete open or closing tag alone on a line (excluding rule 1 tags).
	if allowRule7 {
		if _, endIdx, ok := parseRawHTMLInline(rest, 0); ok {
			if strings.Trim(rest[endIdx:], " \t") == "" {
				return 7
			}
		}
	}
	return 0
}

func matchesHTMLBlockEnd(s string, rule int) bool {
	lower := strings.ToLower(s)
	switch rule {
	case 1:
		return strings.Contains(lower, "</pre>") ||
			strings.Contains(lower, "</script>") ||
			strings.Contains(lower, "</style>") ||
			strings.Contains(lower, "</textarea>")
	case 2:
		return strings.Contains(s, "-->")
	case 3:
		return strings.Contains(s, "?>")
	case 4:
		return strings.ContainsRune(s, '>')
	case 5:
		return strings.Contains(s, "]]>")
	default:
		return false
	}
}

func parseHTMLBlock(lines []srcLine, start, rule int) (*ast.HTMLBlock, int) {
	var b strings.Builder
	i := start
	endOffset := lines[start].end
	for i < len(lines) {
		if (rule == 6 || rule == 7) && i > start && isBlankLine(lines[i].text) {
			break
		}
		if i > start {
			b.WriteByte('\n')
		}
		b.WriteString(lines[i].text)
		endOffset = lines[i].end
		if rule >= 1 && rule <= 5 && matchesHTMLBlockEnd(lines[i].text, rule) {
			i++
			break
		}
		i++
	}
	return &ast.HTMLBlock{
		Raw:  b.String(),
		Rule: rule,
		Span: ast.Span{Start: lines[start].start, End: endOffset},
	}, i
}
