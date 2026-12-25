package parser

import (
	"bytes"
	"html"
	"strings"
	"sync"

	"ekesti.dev/etch-markdown/ast"
	"github.com/yuin/goldmark"
	gast "github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	gparser "github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var gmCache sync.Map // map[Options]goldmark.Markdown

func goldmarkForOptions(opts Options) goldmark.Markdown {
	if v, ok := gmCache.Load(opts); ok {
		return v.(goldmark.Markdown)
	}
	var exts []goldmark.Extender
	if opts.GFM {
		exts = append(exts, extension.GFM)
	}
	if opts.Footnotes {
		exts = append(exts, extension.Footnote)
	}
	if opts.DefinitionLists {
		exts = append(exts, extension.DefinitionList)
	}
	if opts.Math {
		exts = append(exts, goldmarkMath)
	}
	if opts.Highlight {
		exts = append(exts, goldmarkHighlight)
	}
	md := goldmark.New(goldmark.WithExtensions(exts...))
	actual, _ := gmCache.LoadOrStore(opts, md)
	return actual.(goldmark.Markdown)
}

func parseDocument(
	norm string,
	opts Options,
	slugger *ast.Slugger,
	baseOffset int,
	startTaskIdx int,
) *ast.Document {
	var fm *ast.Frontmatter
	bodyOffset := baseOffset
	if opts.Frontmatter && baseOffset == 0 {
		if parsedFM, endOff := parseFrontmatter(norm); parsedFM != nil {
			fm = parsedFM
			bodyOffset = endOff
		}
	}
	doc := parseDocumentTail(norm, opts, slugger, bodyOffset, startTaskIdx, nil, nil, nil)
	doc.Frontmatter = fm
	return doc
}

func parseDocumentTail(
	fullSrc string,
	opts Options,
	slugger *ast.Slugger,
	baseOffset int,
	startTaskIdx int,
	existingRefs map[string]*ast.LinkRef,
	existingFootnotes map[string]*ast.FootnoteDef,
	existingFootnoteOrder []string,
) *ast.Document {
	if slugger == nil {
		slugger = ast.NewSlugger()
	}
	if baseOffset > len(fullSrc) {
		baseOffset = len(fullSrc)
	}
	bodyStr := fullSrc[baseOffset:]
	bodyBytes := []byte(bodyStr)

	md := goldmarkForOptions(opts)
	pc := gparser.NewContext()
	for label, ref := range existingRefs {
		if ref == nil {
			continue
		}
		pc.AddReference(gparser.NewReference([]byte(label), []byte(ref.Dest), []byte(ref.Title)))
	}

	root := md.Parser().Parse(text.NewReader(bodyBytes), gparser.WithContext(pc))

	conv := &gmConverter{
		src:           bodyBytes,
		srcStr:        bodyStr,
		baseOffset:    baseOffset,
		opts:          opts,
		slugger:       slugger,
		taskCounter:   startTaskIdx,
		refs:          copyRefs(existingRefs),
		footnotes:     copyFootnotes(existingFootnotes),
		footnoteOrder: append([]string(nil), existingFootnoteOrder...),
		fnLabelByIdx:  make(map[int]string),
	}
	if conv.refs == nil {
		conv.refs = make(map[string]*ast.LinkRef)
	}
	if conv.footnotes == nil {
		conv.footnotes = make(map[string]*ast.FootnoteDef)
	}

	// Collect link reference definitions from Goldmark's parse context.
	for _, r := range pc.References() {
		lbl := normalizeRefLabel(string(r.Label()))
		if lbl == "" {
			continue
		}
		if _, exists := conv.refs[lbl]; !exists {
			conv.refs[lbl] = &ast.LinkRef{
				Label: lbl,
				Dest:  string(r.Destination()),
				Title: string(r.Title()),
			}
		}
	}

	// Pre-scan FootnoteList so FootnoteLink nodes know their exact string labels!
	for child := root.FirstChild(); child != nil; child = child.NextSibling() {
		if fl, ok := child.(*east.FootnoteList); ok {
			for fnNode := fl.FirstChild(); fnNode != nil; fnNode = fnNode.NextSibling() {
				if fn, ok := fnNode.(*east.Footnote); ok {
					conv.fnLabelByIdx[fn.Index] = string(fn.Ref)
				}
			}
		}
	}

	blocks := conv.convertChildBlocks(root, 0)

	// Convert Goldmark FootnoteList definitions into Document.Footnotes & FootnoteOrder.
	for child := root.FirstChild(); child != nil; child = child.NextSibling() {
		fl, ok := child.(*east.FootnoteList)
		if !ok {
			continue
		}
		for fnNode := fl.FirstChild(); fnNode != nil; fnNode = fnNode.NextSibling() {
			fn, ok := fnNode.(*east.Footnote)
			if !ok {
				continue
			}
			label := string(fn.Ref)
			fnBlocks := conv.convertChildBlocks(fn, 0)
			sp := conv.blockSpan(fn, fnBlocks)
			def := &ast.FootnoteDef{
				Label:  label,
				Index:  fn.Index,
				Blocks: fnBlocks,
				Span:   sp,
			}
			conv.footnotes[label] = def
			if !containsString(conv.footnoteOrder, label) {
				conv.footnoteOrder = append(conv.footnoteOrder, label)
			}
		}
	}

	// Finalize hashes for top-level blocks.
	hashes := make([]uint64, len(blocks))
	for i, b := range blocks {
		hashes[i] = ast.HashBlock(b)
	}

	return &ast.Document{
		Source:        fullSrc,
		Blocks:        blocks,
		BlockHashes:   hashes,
		References:    conv.refs,
		Footnotes:     conv.footnotes,
		FootnoteOrder: conv.footnoteOrder,
	}
}

func parseInlinesGoldmark(norm string, opts Options) []ast.Inline {
	if norm == "" {
		return nil
	}
	md := goldmarkForOptions(opts)
	bodyBytes := []byte(norm)
	pc := gparser.NewContext()
	root := md.Parser().Parse(text.NewReader(bodyBytes), gparser.WithContext(pc))

	conv := &gmConverter{
		src:          bodyBytes,
		srcStr:       norm,
		baseOffset:   0,
		opts:         opts,
		slugger:      ast.NewSlugger(),
		refs:         make(map[string]*ast.LinkRef),
		footnotes:    make(map[string]*ast.FootnoteDef),
		fnLabelByIdx: make(map[int]string),
	}

	var out []ast.Inline
	for child := root.FirstChild(); child != nil; child = child.NextSibling() {
		switch x := child.(type) {
		case *gast.Paragraph:
			out = append(out, conv.convertInlines(x, 0)...)
		case *gast.TextBlock:
			out = append(out, conv.convertInlines(x, 0)...)
		default:
			// Fallback for inline snippets that look like block constructs:
			// convert any inline children if present.
			if child.HasChildren() {
				out = append(out, conv.convertInlines(child, 0)...)
			}
		}
	}
	return out
}

type gmConverter struct {
	src           []byte
	srcStr        string
	baseOffset    int
	opts          Options
	slugger       *ast.Slugger
	taskCounter   int
	refs          map[string]*ast.LinkRef
	footnotes     map[string]*ast.FootnoteDef
	footnoteOrder []string
	fnLabelByIdx  map[int]string
}

func (c *gmConverter) convertChildBlocks(parent gast.Node, minPos int) []ast.Block {
	var blocks []ast.Block
	cursor := minPos
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		// Skip Goldmark's synthetic FootnoteList & LinkReferenceDefinition nodes.
		if _, isFL := child.(*east.FootnoteList); isFL {
			continue
		}
		if _, isRef := child.(*gast.LinkReferenceDefinition); isRef {
			continue
		}
		b := c.convertBlock(child, cursor)
		if b != nil {
			blocks = append(blocks, b)
			if sp := b.SourceSpan(); sp.IsValid() && sp.End-c.baseOffset > cursor {
				cursor = sp.End - c.baseOffset
			}
		}
	}
	return blocks
}

func (c *gmConverter) convertBlock(node gast.Node, minPos int) ast.Block {
	switch n := node.(type) {
	case *gast.Heading:
		inlines := c.convertInlines(n, minPos)
		slug := c.slugger.Slug(ast.PlainText(inlines))
		sp, setext := c.headingSpanAndSetext(n, minPos)
		return &ast.Heading{
			Level:    n.Level,
			Slug:     slug,
			Setext:   setext,
			Children: inlines,
			Span:     sp,
		}

	case *gast.Paragraph:
		inlines := c.convertInlines(n, minPos)
		sp := c.linesSpan(n.Lines(), minPos)
		return &ast.Paragraph{
			Children: inlines,
			Span:     sp,
		}

	case *gast.TextBlock:
		inlines := c.convertInlines(n, minPos)
		sp := c.linesSpan(n.Lines(), minPos)
		return &ast.Paragraph{
			Children: inlines,
			Span:     sp,
		}

	case *gast.ThematicBreak:
		sp, marker := c.thematicBreakSpan(minPos)
		return &ast.ThematicBreak{
			Marker: marker,
			Span:   sp,
		}

	case *gast.FencedCodeBlock:
		return c.convertFencedCodeBlock(n, minPos)

	case *gast.CodeBlock:
		code := c.linesText(n.Lines())
		sp := c.indentedCodeSpan(n.Lines(), minPos)
		return &ast.CodeBlock{
			Code:   code,
			Fenced: false,
			Span:   sp,
		}

	case *gmMathBlock:
		rawTex := c.linesText(n.Lines())
		tex, tag := extractMathTag(rawTex)
		return &ast.MathBlock{
			Tex:       tex,
			Delimiter: n.Delimiter,
			Tag:       tag,
			Span:      ast.Span{Start: c.baseOffset + n.StartPos, End: c.baseOffset + n.EndPos},
		}

	case *gast.Blockquote:
		return c.convertBlockquoteOrCallout(n, minPos)

	case *gast.List:
		return c.convertList(n, minPos)

	case *east.Table:
		return c.convertTable(n, minPos)

	case *east.DefinitionList:
		return c.convertDefinitionList(n, minPos)

	case *gast.HTMLBlock:
		var sb strings.Builder
		lines := n.Lines()
		for i := 0; i < lines.Len(); i++ {
			seg := lines.At(i)
			sb.Write(seg.Value(c.src))
		}
		if n.HasClosure() {
			cl := n.ClosureLine
			sb.Write(cl.Value(c.src))
		}
		sp := c.htmlBlockSpan(n, minPos)
		return &ast.HTMLBlock{
			Raw:  sb.String(),
			Rule: int(n.HTMLBlockType),
			Span: sp,
		}

	default:
		if node.HasChildren() {
			children := c.convertChildBlocks(node, minPos)
			if len(children) == 1 {
				return children[0]
			}
		}
		return nil
	}
}

func (c *gmConverter) convertFencedCodeBlock(n *gast.FencedCodeBlock, minPos int) *ast.CodeBlock {
	var info, lang, meta string
	if n.Info != nil {
		info = strings.TrimSpace(string(n.Info.Segment.Value(c.src)))
		if sp := strings.IndexAny(info, " \t"); sp >= 0 {
			lang = info[:sp]
			meta = strings.TrimSpace(info[sp+1:])
		} else {
			lang = info
		}
	}
	code := c.linesText(n.Lines())

	// Locate opening fence line in c.src to recover FenceChar, FenceLen, and full Span.
	openLineStart := minPos
	if n.Info != nil {
		openLineStart = lineStartOf(c.src, n.Info.Segment.Start)
	} else if n.Lines().Len() > 0 {
		prevEnd := n.Lines().At(0).Start
		if prevEnd > 0 {
			openLineStart = lineStartOf(c.src, prevEnd-1)
		}
	} else {
		// Empty fenced block without info: search forward from minPos for fence line.
		openLineStart = findNextFenceLine(c.src, minPos)
	}

	fenceChar := byte('`')
	fenceLen := 3
	if openLineStart >= 0 && openLineStart < len(c.src) {
		lineEnd := lineEndOf(c.src, openLineStart)
		openLine := c.srcStr[openLineStart:lineEnd]
		if fc, fl, ok := parseFenceOpen(openLine); ok {
			fenceChar, fenceLen = fc, fl
		}
	}

	endPos := len(c.src)
	if openLineStart >= 0 && openLineStart < len(c.src) {
		scanPos := lineEndWithNL(c.src, openLineStart)
		if n.Lines().Len() > 0 {
			lastSeg := n.Lines().At(n.Lines().Len() - 1)
			if lastSeg.Stop > scanPos {
				scanPos = lastSeg.Stop
			}
		}
		// Check if the immediately following line is the closing fence.
		if scanPos < len(c.src) {
			nextEnd := lineEndOf(c.src, scanPos)
			if isFenceClose(c.srcStr[scanPos:nextEnd], fenceChar, fenceLen) {
				endPos = lineEndWithNL(c.src, scanPos)
			} else {
				endPos = scanPos
			}
		} else {
			endPos = scanPos
		}
	}
	if openLineStart < 0 {
		openLineStart = minPos
	}

	return &ast.CodeBlock{
		Lang:      lang,
		Info:      info,
		Meta:      meta,
		Code:      code,
		Fenced:    true,
		FenceChar: fenceChar,
		FenceLen:  fenceLen,
		Span:      ast.Span{Start: c.baseOffset + openLineStart, End: c.baseOffset + endPos},
	}
}

func (c *gmConverter) convertBlockquoteOrCallout(n *gast.Blockquote, minPos int) ast.Block {
	children := c.convertChildBlocks(n, minPos)
	sp := c.containerSpan(children, minPos, '>')

	if c.opts.Callouts && len(children) > 0 {
		if firstPara, ok := children[0].(*ast.Paragraph); ok {
			if kind, title, restInlines, matched := extractCalloutHeader(firstPara); matched {
				var body []ast.Block
				if len(restInlines) > 0 {
					body = append(body, &ast.Paragraph{
						Children: restInlines,
						Span:     firstPara.Span,
					})
				}
				body = append(body, children[1:]...)
				return &ast.Callout{
					Kind:   kind,
					Title:  title,
					Blocks: body,
					Span:   sp,
				}
			}
		}
	}

	return &ast.Blockquote{
		Blocks: children,
		Span:   sp,
	}
}

func extractCalloutHeader(p *ast.Paragraph) (ast.CalloutKind, string, []ast.Inline, bool) {
	if len(p.Children) == 0 {
		return 0, "", nil, false
	}
	firstText, ok := p.Children[0].(*ast.Text)
	if !ok {
		return 0, "", nil, false
	}
	// First text must start with "[!" and contain "]".
	raw := firstText.Value
	if !strings.HasPrefix(raw, "[!") {
		return 0, "", nil, false
	}
	closeIdx := strings.IndexByte(raw, ']')
	if closeIdx < 3 {
		return 0, "", nil, false
	}
	kind, ok := ast.ParseCalloutKind(raw[2:closeIdx])
	if !ok {
		return 0, "", nil, false
	}

	// Collect optional custom title on the first line (up to first SoftBreak/HardBreak).
	afterBracket := raw[closeIdx+1:]
	var titleParts []string
	if t := strings.TrimSpace(afterBracket); t != "" {
		titleParts = append(titleParts, t)
	}

	restStart := len(p.Children)
	for i := 1; i < len(p.Children); i++ {
		switch p.Children[i].(type) {
		case *ast.SoftBreak, *ast.HardBreak:
			restStart = i + 1
			goto doneHeader
		default:
			titleParts = append(titleParts, ast.PlainText([]ast.Inline{p.Children[i]}))
		}
	}
doneHeader:
	title := strings.TrimSpace(strings.Join(titleParts, ""))
	var rest []ast.Inline
	if restStart < len(p.Children) {
		rest = p.Children[restStart:]
	}
	return kind, title, rest, true
}

func (c *gmConverter) convertList(n *gast.List, minPos int) *ast.List {
	var items []*ast.ListItem
	cursor := minPos
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		li, ok := child.(*gast.ListItem)
		if !ok {
			continue
		}
		item := c.convertListItem(li, cursor)
		items = append(items, item)
		if item.Span.IsValid() && item.Span.End-c.baseOffset > cursor {
			cursor = item.Span.End - c.baseOffset
		}
	}
	var start, end int
	if len(items) > 0 {
		start = items[0].Span.Start
		end = items[len(items)-1].Span.End
	} else {
		start = c.baseOffset + minPos
		end = start
	}
	delim := n.Marker
	if delim == 0 {
		if n.IsOrdered() {
			delim = '.'
		} else {
			delim = '-'
		}
	}
	return &ast.List{
		Ordered:   n.IsOrdered(),
		Start:     n.Start,
		Delimiter: delim,
		Tight:     n.IsTight,
		Items:     items,
		Span:      ast.Span{Start: start, End: end},
	}
}

func (c *gmConverter) convertListItem(n *gast.ListItem, minPos int) *ast.ListItem {
	isTask := false
	checked := false
	taskIdx := -1

	// Goldmark's TaskList extension inserts *east.TaskCheckBox as the first inline
	// child of the first Paragraph/TextBlock inside the ListItem.
	if firstBlock := n.FirstChild(); firstBlock != nil {
		if cb, ok := firstBlock.FirstChild().(*east.TaskCheckBox); ok {
			isTask = true
			checked = cb.IsChecked
			taskIdx = c.taskCounter
			c.taskCounter++
		}
	}

	blocks := c.convertChildBlocks(n, minPos)
	sp := c.blockSpan(n, blocks)
	// Expand start to beginning of the list marker line.
	if sp.IsValid() {
		ls := lineStartOf(c.src, max(sp.Start-c.baseOffset, 0))
		if c.baseOffset+ls < sp.Start {
			sp.Start = c.baseOffset + ls
		}
	}
	return &ast.ListItem{
		Task:      isTask,
		Checked:   checked,
		TaskIndex: taskIdx,
		Blocks:    blocks,
		Span:      sp,
	}
}

func (c *gmConverter) convertTable(n *east.Table, minPos int) *ast.Table {
	aligns := make([]ast.Alignment, len(n.Alignments))
	for i, a := range n.Alignments {
		switch a {
		case east.AlignLeft:
			aligns[i] = ast.AlignLeft
		case east.AlignCenter:
			aligns[i] = ast.AlignCenter
		case east.AlignRight:
			aligns[i] = ast.AlignRight
		default:
			aligns[i] = ast.AlignNone
		}
	}

	var header ast.TableRow
	var rows []ast.TableRow
	cursor := minPos
	startPos := -1
	endPos := -1

	for rowNode := n.FirstChild(); rowNode != nil; rowNode = rowNode.NextSibling() {
		var cells []ast.TableCell
		rowStart := -1
		rowEnd := -1
		for cellNode := rowNode.FirstChild(); cellNode != nil; cellNode = cellNode.NextSibling() {
			tc, ok := cellNode.(*east.TableCell)
			if !ok {
				continue
			}
			inlines := c.convertInlines(tc, cursor)
			csp := c.linesSpan(tc.Lines(), cursor)
			if csp.IsValid() {
				if rowStart < 0 || csp.Start < rowStart {
					rowStart = csp.Start
				}
				if csp.End > rowEnd {
					rowEnd = csp.End
				}
				if csp.End-c.baseOffset > cursor {
					cursor = csp.End - c.baseOffset
				}
			}
			var align ast.Alignment
			switch tc.Alignment {
			case east.AlignLeft:
				align = ast.AlignLeft
			case east.AlignCenter:
				align = ast.AlignCenter
			case east.AlignRight:
				align = ast.AlignRight
			}
			cells = append(cells, ast.TableCell{
				Children: inlines,
				Align:    align,
				Span:     csp,
			})
		}
		rsp := ast.Span{Start: rowStart, End: rowEnd}
		if rowStart >= 0 {
			ls := c.baseOffset + lineStartOf(c.src, rowStart-c.baseOffset)
			le := c.baseOffset + lineEndWithNL(c.src, max(rowEnd-c.baseOffset-1, 0))
			rsp = ast.Span{Start: ls, End: le}
			if startPos < 0 || ls < startPos {
				startPos = ls
			}
			if le > endPos {
				endPos = le
			}
		}
		tr := ast.TableRow{Cells: cells, Span: rsp}
		if _, isHdr := rowNode.(*east.TableHeader); isHdr {
			header = tr
		} else {
			rows = append(rows, tr)
		}
	}

	if startPos < 0 {
		startPos = c.baseOffset + minPos
		endPos = startPos
	}
	return &ast.Table{
		Aligns: aligns,
		Header: header,
		Rows:   rows,
		Span:   ast.Span{Start: startPos, End: endPos},
	}
}

func (c *gmConverter) convertDefinitionList(n *east.DefinitionList, minPos int) *ast.DefinitionList {
	var items []ast.DefinitionItem
	cursor := minPos
	startPos := -1
	endPos := -1

	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		switch x := child.(type) {
		case *east.DefinitionTerm:
			term := c.convertInlines(x, cursor)
			tsp := c.linesSpan(x.Lines(), cursor)
			if tsp.IsValid() {
				if startPos < 0 || tsp.Start < startPos {
					startPos = tsp.Start
				}
				if tsp.End > endPos {
					endPos = tsp.End
				}
				if tsp.End-c.baseOffset > cursor {
					cursor = tsp.End - c.baseOffset
				}
			}
			items = append(items, ast.DefinitionItem{
				Term: term,
				Span: tsp,
			})
		case *east.DefinitionDescription:
			blocks := c.convertChildBlocks(x, cursor)
			dsp := c.blockSpan(x, blocks)
			if dsp.IsValid() {
				if startPos < 0 || dsp.Start < startPos {
					startPos = dsp.Start
				}
				if dsp.End > endPos {
					endPos = dsp.End
				}
				if dsp.End-c.baseOffset > cursor {
					cursor = dsp.End - c.baseOffset
				}
			}
			if len(items) == 0 {
				items = append(items, ast.DefinitionItem{})
			}
			last := &items[len(items)-1]
			last.Definitions = append(last.Definitions, blocks)
			if dsp.IsValid() && dsp.End > last.Span.End {
				last.Span.End = dsp.End
			}
		}
	}

	if startPos < 0 {
		startPos = c.baseOffset + minPos
		endPos = startPos
	}
	return &ast.DefinitionList{
		Items: items,
		Span:  ast.Span{Start: startPos, End: endPos},
	}
}

func (c *gmConverter) convertInlines(parent gast.Node, minPos int) []ast.Inline {
	var out []ast.Inline
	cursor := minPos
	if parent.Type() == gast.TypeBlock && parent.Lines().Len() > 0 {
		if s := parent.Lines().At(0).Start; s > cursor {
			cursor = s
		}
	}

	skipNextLeadingSpace := false
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		// Skip Goldmark's synthetic TaskCheckBox (already captured on ListItem)
		// and FootnoteBacklink (view renders its own backlinks).
		if _, ok := child.(*east.TaskCheckBox); ok {
			skipNextLeadingSpace = true
			continue
		}
		if _, ok := child.(*east.FootnoteBacklink); ok {
			continue
		}

		items, nextCursor := c.convertInline(child, cursor, skipNextLeadingSpace)
		skipNextLeadingSpace = false
		out = append(out, items...)
		if nextCursor > cursor {
			cursor = nextCursor
		}
	}
	return coalesceAdjacentText(out)
}

func (c *gmConverter) convertInline(node gast.Node, cursor int, trimLeadSpace bool) ([]ast.Inline, int) {
	switch n := node.(type) {
	case *gast.Text:
		seg := n.Segment
		val := string(seg.Value(c.src))
		start := seg.Start
		if trimLeadSpace && strings.HasPrefix(val, " ") {
			val = val[1:]
			start++
		}
		if !n.IsRaw() {
			val = decodeGoldmarkText(val)
		}
		var out []ast.Inline
		if val != "" {
			out = append(out, &ast.Text{
				Value: val,
				Span:  ast.Span{Start: c.baseOffset + start, End: c.baseOffset + seg.Stop},
			})
		}
		if n.HardLineBreak() || (n.SoftLineBreak() && c.opts.HardWraps) {
			out = append(out, &ast.HardBreak{
				Span: ast.Span{Start: c.baseOffset + seg.Stop, End: c.baseOffset + min(seg.Stop+1, len(c.src))},
			})
		} else if n.SoftLineBreak() {
			out = append(out, &ast.SoftBreak{
				Span: ast.Span{Start: c.baseOffset + seg.Stop, End: c.baseOffset + min(seg.Stop+1, len(c.src))},
			})
		}
		return out, max(cursor, seg.Stop)

	case *gast.String:
		val := string(n.Value)
		if !n.IsRaw() && !n.IsCode() {
			val = html.UnescapeString(val)
		}
		if val == "" {
			return nil, cursor
		}
		return []ast.Inline{&ast.Text{
			Value: val,
			Span:  ast.Span{Start: c.baseOffset + cursor, End: c.baseOffset + cursor},
		}}, cursor

	case *gast.CodeSpan:
		var sb strings.Builder
		firstStart := -1
		lastEnd := cursor
		for ch := n.FirstChild(); ch != nil; ch = ch.NextSibling() {
			if t, ok := ch.(*gast.Text); ok {
				if firstStart < 0 {
					firstStart = t.Segment.Start
				}
				if t.Segment.Stop > lastEnd {
					lastEnd = t.Segment.Stop
				}
				sb.Write(t.Segment.Value(c.src))
				if t.SoftLineBreak() {
					sb.WriteByte(' ')
				}
			}
		}
		code := sb.String()
		// CommonMark: strip one leading & trailing space if code begins and ends with space and is not all spaces.
		if len(code) >= 2 && code[0] == ' ' && code[len(code)-1] == ' ' && strings.Trim(code, " ") != "" {
			code = code[1 : len(code)-1]
		}
		start := cursor
		if firstStart >= 0 {
			start = firstStart
			for start > 0 && c.src[start-1] == '`' {
				start--
			}
		}
		end := lastEnd
		for end < len(c.src) && c.src[end] == '`' {
			end++
		}
		return []ast.Inline{&ast.CodeSpan{
			Code: code,
			Span: ast.Span{Start: c.baseOffset + start, End: c.baseOffset + end},
		}}, max(cursor, end)

	case *gast.Emphasis:
		children := c.convertInlines(n, cursor)
		sp := inlineSliceSpan(children, c.baseOffset+cursor)
		next := max(cursor, sp.End-c.baseOffset)
		if n.Level >= 2 {
			return []ast.Inline{&ast.Strong{Children: children, Span: sp}}, next
		}
		return []ast.Inline{&ast.Emphasis{Children: children, Span: sp}}, next

	case *east.Strikethrough:
		children := c.convertInlines(n, cursor)
		sp := inlineSliceSpan(children, c.baseOffset+cursor)
		return []ast.Inline{&ast.Strikethrough{Children: children, Span: sp}}, max(cursor, sp.End-c.baseOffset)

	case *gmHighlight:
		children := c.convertInlines(n, cursor)
		sp := inlineSliceSpan(children, c.baseOffset+cursor)
		return []ast.Inline{&ast.Highlight{Children: children, Span: sp}}, max(cursor, sp.End-c.baseOffset)

	case *gmMathInline:
		return []ast.Inline{&ast.MathInline{
			Tex:       n.Tex,
			Delimiter: n.Delimiter,
			Span:      ast.Span{Start: c.baseOffset + n.StartPos, End: c.baseOffset + n.EndPos},
		}}, max(cursor, n.EndPos)

	case *gast.Link:
		children := c.convertInlines(n, cursor)
		sp := c.linkSpan(children, cursor, false)
		refLabel := ""
		if n.Reference != nil {
			refLabel = normalizeRefLabel(string(n.Reference.Value))
		}
		return []ast.Inline{&ast.Link{
			Dest:     string(n.Destination),
			Title:    string(n.Title),
			RefLabel: refLabel,
			Children: children,
			Span:     sp,
		}}, max(cursor, sp.End-c.baseOffset)

	case *gast.Image:
		children := c.convertInlines(n, cursor)
		sp := c.linkSpan(children, cursor, true)
		return []ast.Inline{&ast.Image{
			Dest:     string(n.Destination),
			Title:    string(n.Title),
			Alt:      ast.PlainText(children),
			Children: children,
			Span:     sp,
		}}, max(cursor, sp.End-c.baseOffset)

	case *gast.AutoLink:
		label := string(n.Label(c.src))
		dest := string(n.URL(c.src))
		isEmail := n.AutoLinkType == gast.AutoLinkEmail
		if isEmail && !strings.HasPrefix(strings.ToLower(dest), "mailto:") {
			dest = "mailto:" + dest
		}
		sp := c.autoLinkSpan(label, cursor)
		return []ast.Inline{&ast.AutoLink{
			Dest:  dest,
			Label: label,
			Email: isEmail,
			Span:  sp,
		}}, max(cursor, sp.End-c.baseOffset)

	case *east.FootnoteLink:
		label := c.fnLabelByIdx[n.Index]
		sp := c.footnoteRefSpan(label, cursor)
		return []ast.Inline{&ast.FootnoteRef{
			Label: label,
			Index: n.Index,
			Span:  sp,
		}}, max(cursor, sp.End-c.baseOffset)

	case *gast.RawHTML:
		var sb strings.Builder
		segs := n.Segments
		start := cursor
		end := cursor
		if segs != nil && segs.Len() > 0 {
			start = segs.At(0).Start
			end = segs.At(segs.Len() - 1).Stop
			for i := 0; i < segs.Len(); i++ {
				seg := segs.At(i)
				sb.Write(seg.Value(c.src))
			}
		}
		return []ast.Inline{&ast.HTMLInline{
			Raw:  sb.String(),
			Span: ast.Span{Start: c.baseOffset + start, End: c.baseOffset + end},
		}}, max(cursor, end)

	default:
		if node.HasChildren() {
			children := c.convertInlines(node, cursor)
			sp := inlineSliceSpan(children, c.baseOffset+cursor)
			return children, max(cursor, sp.End-c.baseOffset)
		}
		return nil, cursor
	}
}

// linkSpan computes the exact source byte span [start, end) of a Markdown link
// or image node, including '[' / '![' and trailing '(dest "title")' or '[ref]'.
func (c *gmConverter) linkSpan(children []ast.Inline, cursor int, isImage bool) ast.Span {
	childStart := -1
	childEnd := -1
	for _, ch := range children {
		sp := ch.SourceSpan()
		if !sp.IsValid() {
			continue
		}
		if childStart < 0 || sp.Start < childStart {
			childStart = sp.Start
		}
		if sp.End > childEnd {
			childEnd = sp.End
		}
	}

	var openBracket int
	if childStart >= c.baseOffset {
		// Scan backward from first child's start for '['.
		openBracket = childStart - c.baseOffset
		for openBracket > 0 && c.src[openBracket] != '[' {
			openBracket--
		}
		if openBracket > 0 && c.src[openBracket] != '[' {
			openBracket = cursor
		}
	} else {
		// Empty label link/image like ![](url) or [](url)
		idx := bytes.IndexByte(c.src[cursor:], '[')
		if idx >= 0 {
			openBracket = cursor + idx
		} else {
			openBracket = cursor
		}
	}

	start := openBracket
	if isImage && start > 0 && c.src[start-1] == '!' {
		start--
	}

	// Scan forward from end of label children past matching ']' and optional (...) or [...].
	pos := openBracket + 1
	if childEnd >= c.baseOffset && childEnd-c.baseOffset > pos {
		pos = childEnd - c.baseOffset
	}
	for pos < len(c.src) && c.src[pos] != ']' {
		if c.src[pos] == '\\' && pos+1 < len(c.src) {
			pos += 2
			continue
		}
		pos++
	}
	if pos < len(c.src) && c.src[pos] == ']' {
		pos++ // consume ']'
		if pos < len(c.src) && c.src[pos] == '(' {
			pos = scanBalancedParens(c.src, pos)
		} else if pos < len(c.src) && c.src[pos] == '[' {
			pos = scanBracketRef(c.src, pos)
		}
	}
	return ast.Span{Start: c.baseOffset + start, End: c.baseOffset + pos}
}

func scanBalancedParens(src []byte, openIdx int) int {
	i := openIdx + 1
	depth := 1
	inAngle := false
	inQuote := byte(0)
	for i < len(src) && depth > 0 {
		b := src[i]
		if b == '\\' && i+1 < len(src) {
			i += 2
			continue
		}
		if inQuote != 0 {
			if b == inQuote {
				inQuote = 0
			}
			i++
			continue
		}
		if inAngle {
			if b == '>' {
				inAngle = false
			}
			i++
			continue
		}
		switch b {
		case '<':
			inAngle = true
		case '"', '\'':
			inQuote = b
		case '(':
			depth++
		case ')':
			depth--
		}
		i++
	}
	return i
}

func scanBracketRef(src []byte, openIdx int) int {
	i := openIdx + 1
	for i < len(src) {
		if src[i] == '\\' && i+1 < len(src) {
			i += 2
			continue
		}
		if src[i] == ']' {
			return i + 1
		}
		i++
	}
	return i
}

func (c *gmConverter) autoLinkSpan(label string, cursor int) ast.Span {
	if label == "" || cursor >= len(c.src) {
		return ast.Span{Start: c.baseOffset + cursor, End: c.baseOffset + cursor}
	}
	idx := strings.Index(c.srcStr[cursor:], label)
	if idx < 0 {
		return ast.Span{Start: c.baseOffset + cursor, End: c.baseOffset + cursor}
	}
	s := cursor + idx
	e := s + len(label)
	// Include CommonMark <...> delimiters if directly wrapping label.
	if s > 0 && c.src[s-1] == '<' && e < len(c.src) && c.src[e] == '>' {
		s--
		e++
	}
	return ast.Span{Start: c.baseOffset + s, End: c.baseOffset + e}
}

func (c *gmConverter) footnoteRefSpan(label string, cursor int) ast.Span {
	needle := "[^" + label + "]"
	if cursor < len(c.src) {
		if idx := strings.Index(c.srcStr[cursor:], needle); idx >= 0 {
			s := cursor + idx
			return ast.Span{Start: c.baseOffset + s, End: c.baseOffset + s + len(needle)}
		}
	}
	return ast.Span{Start: c.baseOffset + cursor, End: c.baseOffset + cursor}
}

func (c *gmConverter) linesSpan(lines *text.Segments, fallback int) ast.Span {
	if lines == nil || lines.Len() == 0 {
		return ast.Span{Start: c.baseOffset + fallback, End: c.baseOffset + fallback}
	}
	s := lines.At(0).Start
	e := lines.At(lines.Len() - 1).Stop
	return ast.Span{Start: c.baseOffset + s, End: c.baseOffset + e}
}

func (c *gmConverter) linesText(lines *text.Segments) string {
	if lines == nil || lines.Len() == 0 {
		return ""
	}
	var sb strings.Builder
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		sb.Write(seg.Value(c.src))
	}
	return sb.String()
}

func (c *gmConverter) headingSpanAndSetext(n *gast.Heading, minPos int) (ast.Span, bool) {
	lines := n.Lines()
	if lines == nil || lines.Len() == 0 {
		return ast.Span{Start: c.baseOffset + minPos, End: c.baseOffset + minPos}, false
	}
	firstStart := lineStartOf(c.src, lines.At(0).Start)
	lastStop := lines.At(lines.Len() - 1).Stop
	end := lineEndWithNL(c.src, max(lastStop-1, firstStart))

	// Check if ATX heading starts with '#' on firstStart.
	trimmedOpen := strings.TrimLeft(c.srcStr[firstStart:lineEndOf(c.src, firstStart)], " \t")
	if strings.HasPrefix(trimmedOpen, "#") {
		return ast.Span{Start: c.baseOffset + firstStart, End: c.baseOffset + end}, false
	}
	// Otherwise Setext heading: underline === or --- sits on the line immediately following end.
	if end < len(c.src) {
		ulEnd := lineEndOf(c.src, end)
		ul := strings.TrimSpace(c.srcStr[end:ulEnd])
		if len(ul) > 0 && (strings.Trim(ul, "=") == "" || strings.Trim(ul, "-") == "") {
			return ast.Span{Start: c.baseOffset + firstStart, End: c.baseOffset + lineEndWithNL(c.src, end)}, true
		}
	}
	return ast.Span{Start: c.baseOffset + firstStart, End: c.baseOffset + end}, false
}

func (c *gmConverter) thematicBreakSpan(minPos int) (ast.Span, byte) {
	pos := minPos
	for pos < len(c.src) {
		le := lineEndOf(c.src, pos)
		line := strings.TrimSpace(c.srcStr[pos:le])
		if len(line) >= 3 {
			first := line[0]
			if first == '-' || first == '*' || first == '_' {
				clean := strings.ReplaceAll(strings.ReplaceAll(line, " ", ""), "\t", "")
				if len(clean) >= 3 && strings.Trim(clean, string(first)) == "" {
					return ast.Span{Start: c.baseOffset + pos, End: c.baseOffset + lineEndWithNL(c.src, pos)}, first
				}
			}
		}
		next := lineEndWithNL(c.src, pos)
		if next <= pos {
			break
		}
		pos = next
	}
	return ast.Span{Start: c.baseOffset + minPos, End: c.baseOffset + minPos}, '-'
}

func (c *gmConverter) indentedCodeSpan(lines *text.Segments, minPos int) ast.Span {
	if lines == nil || lines.Len() == 0 {
		return ast.Span{Start: c.baseOffset + minPos, End: c.baseOffset + minPos}
	}
	s := lineStartOf(c.src, lines.At(0).Start)
	e := lines.At(lines.Len() - 1).Stop
	return ast.Span{Start: c.baseOffset + s, End: c.baseOffset + e}
}

func (c *gmConverter) htmlBlockSpan(n *gast.HTMLBlock, minPos int) ast.Span {
	lines := n.Lines()
	if lines == nil || lines.Len() == 0 {
		if n.HasClosure() {
			return ast.Span{Start: c.baseOffset + n.ClosureLine.Start, End: c.baseOffset + n.ClosureLine.Stop}
		}
		return ast.Span{Start: c.baseOffset + minPos, End: c.baseOffset + minPos}
	}
	s := lines.At(0).Start
	e := lines.At(lines.Len() - 1).Stop
	if n.HasClosure() && n.ClosureLine.Stop > e {
		e = n.ClosureLine.Stop
	}
	return ast.Span{Start: c.baseOffset + s, End: c.baseOffset + e}
}

func (c *gmConverter) containerSpan(children []ast.Block, minPos int, prefix byte) ast.Span {
	if len(children) == 0 {
		return ast.Span{Start: c.baseOffset + minPos, End: c.baseOffset + minPos}
	}
	s := children[0].SourceSpan().Start
	e := children[len(children)-1].SourceSpan().End
	// Snap start to line start containing '>' prefix if present.
	relS := max(s-c.baseOffset, 0)
	ls := lineStartOf(c.src, relS)
	if ls < relS && bytes.IndexByte(c.src[ls:relS], prefix) >= 0 {
		s = c.baseOffset + ls
	}
	return ast.Span{Start: s, End: e}
}

func (c *gmConverter) blockSpan(n gast.Node, children []ast.Block) ast.Span {
	if len(children) > 0 {
		return ast.Span{
			Start: children[0].SourceSpan().Start,
			End:   children[len(children)-1].SourceSpan().End,
		}
	}
	if n.Type() == gast.TypeBlock && n.Lines().Len() > 0 {
		return c.linesSpan(n.Lines(), 0)
	}
	return ast.Span{}
}

func inlineSliceSpan(inlines []ast.Inline, fallback int) ast.Span {
	start := -1
	end := -1
	for _, inl := range inlines {
		sp := inl.SourceSpan()
		if !sp.IsValid() {
			continue
		}
		if start < 0 || sp.Start < start {
			start = sp.Start
		}
		if sp.End > end {
			end = sp.End
		}
	}
	if start < 0 {
		return ast.Span{Start: fallback, End: fallback}
	}
	return ast.Span{Start: start, End: end}
}

func coalesceAdjacentText(in []ast.Inline) []ast.Inline {
	if len(in) < 2 {
		return in
	}
	out := make([]ast.Inline, 0, len(in))
	for _, n := range in {
		if t, ok := n.(*ast.Text); ok && len(out) > 0 {
			if prev, ok2 := out[len(out)-1].(*ast.Text); ok2 {
				prev.Value += t.Value
				if t.Span.End > prev.Span.End {
					prev.Span.End = t.Span.End
				}
				continue
			}
		}
		out = append(out, n)
	}
	return out
}

// decodeGoldmarkText unescapes CommonMark backslash-escaped ASCII punctuation
// and HTML5 character references (named, decimal, and hex entities).
func decodeGoldmarkText(s string) string {
	if !strings.ContainsAny(s, `\&`) {
		return s
	}
	if strings.IndexByte(s, '\\') >= 0 {
		s = string(util.UnescapePunctuations([]byte(s)))
	}
	if strings.IndexByte(s, '&') >= 0 {
		s = html.UnescapeString(s)
	}
	return s
}

func normalizeRefLabel(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
}

func containsString(ss []string, target string) bool {
	for _, s := range ss {
		if s == target {
			return true
		}
	}
	return false
}

func lineStartOf(src []byte, pos int) int {
	if pos <= 0 {
		return 0
	}
	if pos > len(src) {
		pos = len(src)
	}
	i := pos
	for i > 0 && src[i-1] != '\n' {
		i--
	}
	return i
}

func lineEndOf(src []byte, start int) int {
	i := start
	for i < len(src) && src[i] != '\n' {
		i++
	}
	return i
}

func lineEndWithNL(src []byte, start int) int {
	i := lineEndOf(src, start)
	if i < len(src) && src[i] == '\n' {
		i++
	}
	return i
}

func findNextFenceLine(src []byte, from int) int {
	pos := from
	for pos < len(src) {
		le := lineEndOf(src, pos)
		if _, _, ok := parseFenceOpen(string(src[pos:le])); ok {
			return pos
		}
		next := lineEndWithNL(src, pos)
		if next <= pos {
			break
		}
		pos = next
	}
	return from
}

func parseFenceOpen(line string) (byte, int, bool) {
	trimmed := strings.TrimLeft(line, " \t")
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	fc := trimmed[0]
	if fc != '`' && fc != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == fc {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	return fc, n, true
}

func isFenceClose(line string, fenceChar byte, minLen int) bool {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < minLen {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != fenceChar {
			return false
		}
	}
	return true
}
