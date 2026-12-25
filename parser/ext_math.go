package parser

import (
	"bytes"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	gast "github.com/yuin/goldmark/ast"
	gparser "github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// gmMathBlock is a Goldmark AST block node for $$...$$ and \[...\] display math.
type gmMathBlock struct {
	gast.BaseBlock
	Delimiter string // "$$" or "\\["
	StartPos  int
	EndPos    int
	Closed    bool
}

var kindGMMathBlock = gast.NewNodeKind("EtchMathBlock")

func (n *gmMathBlock) Kind() gast.NodeKind { return kindGMMathBlock }
func (n *gmMathBlock) IsRaw() bool         { return true }
func (n *gmMathBlock) Dump(source []byte, level int) {
	gast.DumpHelper(n, source, level, map[string]string{"Delimiter": n.Delimiter}, nil)
}

// gmMathInline is a Goldmark AST inline node for $...$ and \(...\) inline math.
type gmMathInline struct {
	gast.BaseInline
	Tex       string
	Delimiter string // "$" or "\\("
	StartPos  int
	EndPos    int
}

var kindGMMathInline = gast.NewNodeKind("EtchMathInline")

func (n *gmMathInline) Kind() gast.NodeKind { return kindGMMathInline }
func (n *gmMathInline) Dump(source []byte, level int) {
	gast.DumpHelper(n, source, level, map[string]string{"Tex": n.Tex, "Delimiter": n.Delimiter}, nil)
}

type mathBlockParser struct{}

var defaultMathBlockParser = &mathBlockParser{}

func (b *mathBlockParser) Trigger() []byte {
	return []byte{'$', '\\'}
}

func (b *mathBlockParser) Open(parent gast.Node, reader text.Reader, pc gparser.Context) (gast.Node, gparser.State) {
	line, segment := reader.PeekLine()
	indent, pos := util.IndentWidth(line, reader.LineOffset())
	if indent >= 4 || pos >= len(line) {
		return nil, gparser.NoChildren
	}

	rest := line[pos:]
	var openDelim, closeDelim string
	if bytes.HasPrefix(rest, []byte("$$")) {
		openDelim = "$$"
		closeDelim = "$$"
	} else if bytes.HasPrefix(rest, []byte(`\[`)) {
		openDelim = `\[`
		closeDelim = `\]`
	} else {
		return nil, gparser.NoChildren
	}

	// Single-line display math: $$ ... $$ or \[ ... \]
	afterOpen := bytes.TrimRight(rest[2:], "\r\n")
	trimmedAfter := bytes.TrimSpace(afterOpen)
	if len(trimmedAfter) >= 2 && bytes.HasSuffix(trimmedAfter, []byte(closeDelim)) {
		// Ensure closing delimiter is not preceded by an unescaped backslash when closeDelim=="$$".
		body := bytes.TrimSpace(trimmedAfter[:len(trimmedAfter)-2])
		if len(body) > 0 || len(trimmedAfter) == 2 {
			node := &gmMathBlock{
				Delimiter: openDelim,
				StartPos:  segment.Start + pos,
				EndPos:    segment.Stop,
				Closed:    true,
			}
			// Store exact slice of body inside Lines() via segment coordinates.
			bodyStart := bytes.Index(rest[2:], body)
			if bodyStart >= 0 && len(body) > 0 {
				s := segment.Start + pos + 2 + bodyStart
				node.Lines().Append(text.NewSegment(s, s+len(body)))
			}
			reader.AdvanceToEOL()
			return node, gparser.NoChildren
		}
	}

	node := &gmMathBlock{
		Delimiter: openDelim,
		StartPos:  segment.Start + pos,
		EndPos:    segment.Stop,
		Closed:    false,
	}
	if len(bytes.TrimSpace(afterOpen)) > 0 {
		s := segment.Start + pos + 2
		node.Lines().Append(text.NewSegment(s, segment.Stop))
	}
	reader.AdvanceToEOL()
	return node, gparser.NoChildren
}

func (b *mathBlockParser) Continue(node gast.Node, reader text.Reader, pc gparser.Context) gparser.State {
	mb := node.(*gmMathBlock)
	if mb.Closed {
		return gparser.Close
	}
	line, segment := reader.PeekLine()
	closeDelim := "$$"
	if mb.Delimiter == `\[` {
		closeDelim = `\]`
	}

	trimmed := bytes.TrimSpace(line)
	if bytes.Equal(trimmed, []byte(closeDelim)) {
		mb.Closed = true
		mb.EndPos = segment.Stop
		reader.AdvanceToEOL()
		return gparser.Close
	}
	// Closing delimiter at end of a content line (e.g. "x = 1 $$").
	noNL := bytes.TrimRight(line, "\r\n")
	noTrailWS := bytes.TrimRight(noNL, " \t")
	if bytes.HasSuffix(noTrailWS, []byte(closeDelim)) {
		contentEnd := len(noTrailWS) - len(closeDelim)
		if contentEnd > 0 {
			mb.Lines().Append(text.NewSegment(segment.Start, segment.Start+contentEnd))
		}
		mb.Closed = true
		mb.EndPos = segment.Stop
		reader.AdvanceToEOL()
		return gparser.Close
	}

	mb.Lines().Append(segment)
	mb.EndPos = segment.Stop
	reader.AdvanceToEOL()
	return gparser.Continue | gparser.NoChildren
}

func (b *mathBlockParser) Close(node gast.Node, reader text.Reader, pc gparser.Context) {}

func (b *mathBlockParser) CanInterruptParagraph() bool { return true }
func (b *mathBlockParser) CanAcceptIndentedLine() bool { return true }

type mathInlineParser struct{}

var defaultMathInlineParser = &mathInlineParser{}

func (p *mathInlineParser) Trigger() []byte {
	return []byte{'$', '\\'}
}

func (p *mathInlineParser) Parse(parent gast.Node, block text.Reader, pc gparser.Context) gast.Node {
	line, segment := block.PeekLine()
	if len(line) < 2 {
		return nil
	}

	// Case 1: \( ... \) inline math
	if line[0] == '\\' && line[1] == '(' {
		endIdx := findClosingInlineMathParen(line, 2)
		if endIdx < 0 {
			return nil
		}
		tex := strings.TrimSpace(string(line[2:endIdx]))
		if tex == "" {
			return nil
		}
		consumed := endIdx + 2
		node := &gmMathInline{
			Tex:       tex,
			Delimiter: `\(`,
			StartPos:  segment.Start,
			EndPos:    segment.Start + consumed,
		}
		block.Advance(consumed)
		return node
	}

	// Case 2: $ ... $ inline math (with Pandoc/GitHub currency false-positive guards)
	if line[0] != '$' {
		return nil
	}
	// Do not trigger on $$ (display math) or escaped \$.
	if line[1] == '$' {
		return nil
	}
	before := block.PrecendingCharacter()
	if before == '\\' {
		return nil
	}
	// Currency guard: digit immediately before opening '$' (e.g. "5$ and 10$").
	if before >= '0' && before <= '9' {
		return nil
	}
	// Pandoc/GitHub rule: opening '$' must NOT be followed by space, tab, or newline.
	if line[1] == ' ' || line[1] == '\t' || line[1] == '\n' || line[1] == '\r' {
		return nil
	}

	closeIdx := findClosingDollar(line, 1)
	if closeIdx < 0 {
		return nil
	}
	// Closing '$' must NOT be preceded by whitespace.
	if line[closeIdx-1] == ' ' || line[closeIdx-1] == '\t' {
		return nil
	}
	// Closing '$' must NOT be followed by an ASCII digit (currency like "$5 and $10").
	if closeIdx+1 < len(line) && line[closeIdx+1] >= '0' && line[closeIdx+1] <= '9' {
		return nil
	}

	content := string(line[1:closeIdx])
	if isLikelyCurrencySpan(content, line, closeIdx) {
		return nil
	}

	consumed := closeIdx + 1
	node := &gmMathInline{
		Tex:       content,
		Delimiter: "$",
		StartPos:  segment.Start,
		EndPos:    segment.Start + consumed,
	}
	block.Advance(consumed)
	return node
}

func findClosingInlineMathParen(line []byte, start int) int {
	for i := start; i+1 < len(line); i++ {
		if line[i] == '\\' {
			if line[i+1] == ')' {
				return i
			}
			i++
		}
	}
	return -1
}

func findClosingDollar(line []byte, start int) int {
	for i := start; i < len(line); i++ {
		if line[i] == '\\' && i+1 < len(line) {
			i++
			continue
		}
		if line[i] == '$' {
			// Double $$ does not close single $.
			if i+1 < len(line) && line[i+1] == '$' {
				return -1
			}
			return i
		}
		if line[i] == '\n' {
			return -1
		}
	}
	return -1
}

// isLikelyCurrencySpan rejects accidental matches between two dollar amounts
// on the same line, such as "$5 and $10", "$10-$20", "$5.00, tax $0.50".
func isLikelyCurrencySpan(content string, line []byte, closeIdx int) bool {
	if content == "" {
		return true
	}
	// If content starts with a digit and contains prose words or currency punctuation
	// without LaTeX commands/math operators, treat it as currency.
	if content[0] >= '0' && content[0] <= '9' {
		hasMathSyntax := strings.ContainsAny(content, `\^_{}=<>+-*/()[]|`)
		// Watch out for "$10-$20" or "$100/$200" where the only '-' or '/' is at the very end!
		trimmed := strings.TrimSpace(content)
		if len(trimmed) > 0 {
			last := trimmed[len(trimmed)-1]
			if last == '-' || last == '/' || last == ',' || last == ';' {
				return true
			}
		}
		if !hasMathSyntax {
			// Pure digits/prose like "5 and " or "100 in "
			return true
		}
		// Check for prose words after leading number (e.g. "5.00, tax ")
		for _, r := range content {
			if unicode.IsLetter(r) {
				// Letters without a backslash or '=' in a digit-leading span are prose ("5 and ", "100 to ")
				if !strings.ContainsAny(content, `\=^_`) {
					return true
				}
				break
			}
		}
	}
	// If immediately after the closing '$' is a digit (already checked) or if content ends with whitespace.
	if closeIdx+1 < len(line) && line[closeIdx+1] >= '0' && line[closeIdx+1] <= '9' {
		return true
	}
	return false
}

// extractMathTag strips an explicit \tag{...} from display math and returns (tex, tag).
func extractMathTag(tex string) (string, string) {
	idx := strings.LastIndex(tex, `\tag{`)
	if idx < 0 {
		return strings.TrimSpace(tex), ""
	}
	end := strings.IndexByte(tex[idx+5:], '}')
	if end < 0 {
		return strings.TrimSpace(tex), ""
	}
	tag := strings.TrimSpace(tex[idx+5 : idx+5+end])
	cleaned := strings.TrimSpace(tex[:idx] + tex[idx+5+end+1:])
	return cleaned, tag
}

type mathExtension struct{}

var goldmarkMath = &mathExtension{}

func (e *mathExtension) Extend(m goldmark.Markdown) {
	m.Parser().AddOptions(
		gparser.WithBlockParsers(
			util.Prioritized(defaultMathBlockParser, 100),
		),
		gparser.WithInlineParsers(
			util.Prioritized(defaultMathInlineParser, 150),
		),
	)
}
