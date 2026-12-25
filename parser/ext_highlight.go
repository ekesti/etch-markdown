package parser

import (
	"github.com/yuin/goldmark"
	gast "github.com/yuin/goldmark/ast"
	gparser "github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// gmHighlight is a Goldmark AST inline node for ==highlighted== spans.
type gmHighlight struct {
	gast.BaseInline
}

var kindGMHighlight = gast.NewNodeKind("EtchHighlight")

func (n *gmHighlight) Kind() gast.NodeKind { return kindGMHighlight }
func (n *gmHighlight) Dump(source []byte, level int) {
	gast.DumpHelper(n, source, level, nil, nil)
}

type highlightDelimiterProcessor struct{}

func (p *highlightDelimiterProcessor) IsDelimiter(b byte) bool { return b == '=' }
func (p *highlightDelimiterProcessor) CanOpenCloser(opener, closer *gparser.Delimiter) bool {
	return opener.Char == closer.Char && opener.Length >= 2 && closer.Length >= 2
}
func (p *highlightDelimiterProcessor) OnMatch(consumes int) gast.Node {
	return &gmHighlight{}
}

var defaultHighlightDelim = &highlightDelimiterProcessor{}

type highlightParser struct{}

var defaultHighlightParser = &highlightParser{}

func (s *highlightParser) Trigger() []byte { return []byte{'='} }

func (s *highlightParser) Parse(parent gast.Node, block text.Reader, pc gparser.Context) gast.Node {
	before := block.PrecendingCharacter()
	line, segment := block.PeekLine()
	if len(line) < 2 || line[0] != '=' || line[1] != '=' || before == '=' {
		return nil
	}
	node := gparser.ScanDelimiter(line, before, 2, defaultHighlightDelim)
	if node == nil || node.OriginalLength != 2 {
		return nil
	}
	node.Segment = segment.WithStop(segment.Start + 2)
	block.Advance(2)
	pc.PushDelimiter(node)
	return node
}

type highlightExtension struct{}

var goldmarkHighlight = &highlightExtension{}

func (e *highlightExtension) Extend(m goldmark.Markdown) {
	m.Parser().AddOptions(
		gparser.WithInlineParsers(
			util.Prioritized(defaultHighlightParser, 505),
		),
	)
}
