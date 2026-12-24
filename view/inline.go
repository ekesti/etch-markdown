package view

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"ekesti.dev/etch-markdown/ast"
	mdmath "ekesti.dev/etch-markdown/math"
	"ekesti.dev/etch/gfx/geom"
	"ekesti.dev/etch/gfx/text"
	"ekesti.dev/etch/sys/input"
	"ekesti.dev/etch/ui"
)

type inlineDecoKind uint8

const (
	decoCodePill inlineDecoKind = iota + 1
	decoHighlight
	decoLink
	decoStrike
	decoFootnoteRef
)

type inlineDeco struct {
	kind  inlineDecoKind
	start int // rune start (inclusive)
	end   int // rune end (exclusive)
	href  string
	title string
	label string // footnote label
}

type inlineMathObj struct {
	compiled *mdmath.Compiled
	color    ui.Color
	tex      string
}

type inlineStyleCtx struct {
	bold         bool
	italic       bool
	strike       bool
	highlight    bool
	code         bool
	linkHref     string
	linkTitle    string
	baseFg       ui.Color
	baseFontSize float32
	baseWeight   int
	baseItalic   bool
}

type builtParagraph struct {
	plainText  string
	runes      []rune
	spans      []text.Span
	colorSpans []ui.TextColorSpan
	decos      []inlineDeco
	mathByRune map[int]inlineMathObj
	hasLinks   bool
}

func buildRichInlines(
	inlines []ast.Inline,
	th *Theme,
	baseStyle text.Style,
	baseFg ui.Color,
	trailingCursor bool,
) builtParagraph {
	var bp builtParagraph
	var sb strings.Builder
	runePos := 0

	appendSpan := func(
		s string,
		sp text.Span,
		fg ui.Color,
	) (int, int) {
		if s == "" {
			return runePos, runePos
		}
		start := runePos
		sb.WriteString(s)
		nRunes := utf8.RuneCountInString(s)
		runePos += nRunes
		sp.End = runePos
		bp.spans = append(bp.spans, sp)
		if !fg.IsZero() && fg != baseFg {
			bp.colorSpans = append(bp.colorSpans, ui.TextColorSpan{
				Start: start,
				End:   runePos,
				Color: fg,
			})
		}
		return start, runePos
	}

	makeTextSpan := func(sc inlineStyleCtx) (text.Span, ui.Color) {
		var sp text.Span
		if sc.bold {
			sp.Weight = 700
		} else if sc.baseWeight > 0 {
			sp.Weight = sc.baseWeight
		}
		if sc.italic || sc.baseItalic {
			sp.FontStyle = text.StyleItalic
		}
		fg := sc.baseFg
		if sc.highlight && !th.HighlightFg.IsZero() {
			fg = th.HighlightFg
		}
		if sc.linkHref != "" {
			fg = th.Link
		} else if sc.strike {
			fg = th.Muted
		}
		return sp, fg
	}

	var walk func(nodes []ast.Inline, sc inlineStyleCtx)
	walk = func(nodes []ast.Inline, sc inlineStyleCtx) {
		for _, node := range nodes {
			switch x := node.(type) {
			case *ast.Text:
				if x.Value == "" {
					continue
				}
				sp, fg := makeTextSpan(sc)
				appendSpan(x.Value, sp, fg)

			case *ast.SoftBreak:
				sp, fg := makeTextSpan(sc)
				appendSpan(" ", sp, fg)

			case *ast.HardBreak:
				sp, fg := makeTextSpan(sc)
				appendSpan("\n", sp, fg)

			case *ast.CodeSpan:
				if x.Code == "" {
					continue
				}
				codeSize := sc.baseFontSize * 0.88
				if th.CodeSize > 0 && th.CodeSize <= 2.5 {
					codeSize = sc.baseFontSize * th.CodeSize
				}
				sp := text.Span{
					Family:    th.CodeFontFamily,
					Size:      codeSize,
					FontStyle: text.StyleNormal,
					PaddingX:  4,
				}
				if sc.bold {
					sp.Weight = 600
				}
				fg := th.InlineCodeFg
				if sc.linkHref != "" {
					fg = th.Link
				}
				s0, s1 := appendSpan(x.Code, sp, fg)
				if s1 > s0 {
					bp.decos = append(bp.decos, inlineDeco{
						kind:  decoCodePill,
						start: s0,
						end:   s1,
					})
				}

			case *ast.Emphasis:
				next := sc
				next.italic = true
				walk(x.Children, next)

			case *ast.Strong:
				next := sc
				next.bold = true
				walk(x.Children, next)

			case *ast.Strikethrough:
				next := sc
				next.strike = true
				s0 := runePos
				walk(x.Children, next)
				if runePos > s0 {
					bp.decos = append(bp.decos, inlineDeco{
						kind:  decoStrike,
						start: s0,
						end:   runePos,
					})
				}

			case *ast.Highlight:
				next := sc
				next.highlight = true
				s0 := runePos
				walk(x.Children, next)
				if runePos > s0 {
					bp.decos = append(bp.decos, inlineDeco{
						kind:  decoHighlight,
						start: s0,
						end:   runePos,
					})
				}

			case *ast.Link:
				next := sc
				next.linkHref = x.Dest
				next.linkTitle = x.Title
				s0 := runePos
				walk(x.Children, next)
				if runePos > s0 {
					bp.hasLinks = true
					bp.decos = append(bp.decos, inlineDeco{
						kind:  decoLink,
						start: s0,
						end:   runePos,
						href:  x.Dest,
						title: x.Title,
					})
				}

			case *ast.AutoLink:
				label := x.Label
				if label == "" {
					label = x.Dest
				}
				next := sc
				next.linkHref = x.Dest
				sp, fg := makeTextSpan(next)
				s0, s1 := appendSpan(label, sp, fg)
				if s1 > s0 {
					bp.hasLinks = true
					bp.decos = append(bp.decos, inlineDeco{
						kind:  decoLink,
						start: s0,
						end:   s1,
						href:  x.Dest,
					})
				}

			case *ast.MathInline:
				mathSize := sc.baseFontSize * 1.05
				compiled := mdmath.Compile(x.Tex, mdmath.ModeInline, mdmath.LayoutStyle{
					FontSize:        mathSize,
					IncludeOverflow: true,
				})
				m := compiled.Metrics()
				objW := max(m.Width+2, 4)
				objH := max(m.Ascent, sc.baseFontSize*0.72)
				objD := max(m.Descent, 0)
				sp := text.Span{
					ObjectWidth:   objW,
					ObjectHeight:  objH,
					ObjectDescent: objD,
				}
				ink := th.MathInk
				if sc.linkHref != "" {
					ink = th.Link
				} else if sc.baseFg != th.Foreground && !sc.baseFg.IsZero() {
					ink = sc.baseFg
				}
				s0, _ := appendSpan("\uFFFC", sp, ui.Color{})
				if bp.mathByRune == nil {
					bp.mathByRune = make(map[int]inlineMathObj, 4)
				}
				bp.mathByRune[s0] = inlineMathObj{
					compiled: compiled,
					color:    ink,
					tex:      x.Tex,
				}

			case *ast.FootnoteRef:
				label := fmt.Sprintf("[%d]", x.Index)
				if x.Index <= 0 {
					label = "[" + x.Label + "]"
				}
				sp := text.Span{
					Size:          max(sc.baseFontSize*0.74, 10),
					Weight:        600,
					BaselineShift: sc.baseFontSize * 0.30,
				}
				s0, s1 := appendSpan(label, sp, th.Link)
				if s1 > s0 {
					bp.hasLinks = true
					bp.decos = append(bp.decos, inlineDeco{
						kind:  decoFootnoteRef,
						start: s0,
						end:   s1,
						label: x.Label,
					})
				}

			case *ast.Image:
				alt := x.Alt
				if alt == "" {
					alt = ast.PlainText(x.Children)
				}
				if alt == "" {
					alt = x.Dest
				}
				sp := text.Span{
					Family:   th.FontFamily,
					Size:     max(sc.baseFontSize*0.88, 11),
					PaddingX: 4,
				}
				s0, s1 := appendSpan("["+alt+"]", sp, th.Muted)
				if s1 > s0 {
					bp.decos = append(bp.decos, inlineDeco{
						kind:  decoCodePill,
						start: s0,
						end:   s1,
					})
				}

			case *ast.HTMLInline:
				lower := strings.ToLower(strings.TrimSpace(x.Raw))
				if lower == "<br>" || lower == "<br/>" || lower == "<br />" {
					sp, fg := makeTextSpan(sc)
					appendSpan("\n", sp, fg)
				}
			}
		}
	}

	walk(inlines, inlineStyleCtx{
		baseFg:       baseFg,
		baseFontSize: baseStyle.FontSize(),
		baseWeight:   baseStyle.Weight,
		baseItalic:   baseStyle.Italic,
	})

	if trailingCursor {
		sp := text.Span{
			Weight: 700,
		}
		appendSpan(" ▍", sp, th.Link)
	}

	bp.plainText = sb.String()
	bp.runes = []rune(bp.plainText)
	return bp
}

type inlineParagraphState struct {
	ctrl   *viewCtrl
	ref    ui.Ref
	ts     *text.System
	style  text.Style
	align  text.Align
	baseFg ui.Color
	built  builtParagraph

	layout   *text.Layout
	lastW    float32
	lastText string

	// L1 hover & selection state (redraws via ref.RequestDraw without L2 rebuilds).
	hoverDeco int // index into built.decos, or -1
	dragging  bool
	selAnchor int
	selStart  int
	selEnd    int
}

func (ps *inlineParagraphState) clearSelectionVisual() {
	if ps.selStart != ps.selEnd {
		ps.selStart = 0
		ps.selEnd = 0
		ps.dragging = false
		ps.ref.RequestDraw()
	}
}

func (ps *inlineParagraphState) ensureLayout(width float32) *text.Layout {
	if ps.ts == nil || ps.built.plainText == "" {
		ps.layout = nil
		return nil
	}
	w := width
	if w < 0 || w > 1e6 {
		w = 0
	}
	if ps.layout != nil && ps.lastW == w && ps.lastText == ps.built.plainText {
		return ps.layout
	}
	ps.lastW = w
	ps.lastText = ps.built.plainText
	ps.layout = ps.ts.Layout(text.Params{
		Text:  ps.built.plainText,
		Style: ps.style,
		Width: w,
		Align: ps.align,
		Spans: ps.built.spans,
	})
	return ps.layout
}

func (ps *inlineParagraphState) Measure(_ *ui.LayoutCtx, avail ui.Constraints) ui.Size2D {
	maxW := avail.MaxW
	if maxW <= 0 || maxW > 1e6 {
		maxW = 0
	}
	lay := ps.ensureLayout(maxW)
	if lay == nil {
		lh := ps.style.FontSize() * ps.style.LineHeight
		if lh <= 0 {
			lh = ps.style.FontSize() * 1.5
		}
		return ui.Size2D{W: max(avail.MinW, 0), H: lh}
	}
	w := float32(math.Ceil(float64(lay.Width)))
	if maxW > 0 {
		w = min(max(w, avail.MinW), maxW)
	} else if avail.MinW > w {
		w = avail.MinW
	}
	h := max(float32(math.Ceil(float64(lay.Height))), ps.style.FontSize())
	return ui.Size2D{W: w, H: h}
}

func (ps *inlineParagraphState) Arrange(_ *ui.LayoutCtx, final ui.Size2D) {
	ps.ensureLayout(final.W)
}

func (ps *inlineParagraphState) decoAtPoint(lx, ly float32) int {
	if ps.layout == nil || len(ps.built.decos) == 0 {
		return -1
	}
	var rects [8]text.Rect
	for i := range ps.built.decos {
		d := &ps.built.decos[i]
		if d.kind != decoLink && d.kind != decoFootnoteRef {
			continue
		}
		for _, r := range ps.layout.AppendSelection(rects[:0], d.start, d.end, false) {
			if lx >= r.X-1 && lx <= r.X+r.W+1 && ly >= r.Y-1 && ly <= r.Y+r.H+1 {
				return i
			}
		}
	}
	return -1
}

func (ps *inlineParagraphState) draw(cv *ui.Canvas, rect geom.RectF) {
	if rect.W <= 0 || rect.H <= 0 {
		return
	}
	lay := ps.ensureLayout(float32(rect.W))
	if lay == nil {
		return
	}
	th := &ps.ctrl.theme
	ox, oy := float32(rect.X), float32(rect.Y)
	var rects [16]text.Rect

	// 1. Background pills (inline code & highlight spans).
	for i := range ps.built.decos {
		d := &ps.built.decos[i]
		if d.kind != decoCodePill && d.kind != decoHighlight {
			continue
		}
		selRects := lay.AppendSelection(rects[:0], d.start, d.end, false)
		for _, sr := range selRects {
			r := geom.RectF{
				X: float64(ox + sr.X),
				Y: float64(oy + sr.Y + 1),
				W: float64(sr.W),
				H: float64(max(sr.H-2, 4)),
			}
			if d.kind == decoCodePill {
				cv.FillRoundedRect(r, [4]float32{4, 4, 4, 4}, th.InlineCodeBg)
				if !th.InlineCodeBorder.IsZero() {
					cv.Border(r, [4]float32{4, 4, 4, 4}, 1, th.InlineCodeBorder)
				}
			} else {
				cv.FillRoundedRect(r, [4]float32{3, 3, 3, 3}, th.HighlightBg)
			}
		}
	}

	// 2. Active text selection background.
	if ps.selEnd > ps.selStart {
		for _, sr := range lay.AppendSelection(rects[:0], ps.selStart, ps.selEnd, false) {
			cv.FillRect(geom.RectF{
				X: float64(ox + sr.X),
				Y: float64(oy + sr.Y),
				W: float64(sr.W),
				H: float64(sr.H),
			}, th.Selection)
		}
	}

	// 3. Shaped colored text runs.
	cv.DrawTextColored(ox, oy, lay, ps.baseFg, ps.built.colorSpans)

	// 4. Link underlines (subtle always, crisp emphasized on hover) & strikethroughs.
	for i := range ps.built.decos {
		d := &ps.built.decos[i]
		switch d.kind {
		case decoLink:
			hovered := i == ps.hoverDeco
			col := withAlpha(th.Link, 0.35)
			thickness := float32(1)
			if hovered {
				col = th.LinkHover
				if col.IsZero() {
					col = th.Link
				}
				thickness = 1.4
			}
			for _, sr := range lay.AppendSelection(rects[:0], d.start, d.end, false) {
				uy := oy + sr.Y + sr.H - 1.5
				cv.Line([2]float32{ox + sr.X, uy}, [2]float32{ox + sr.X + sr.W, uy}, thickness, col)
			}
		case decoStrike:
			for _, sr := range lay.AppendSelection(rects[:0], d.start, d.end, false) {
				sy := oy + sr.Y + sr.H*0.52
				cv.Line([2]float32{ox + sr.X, sy}, [2]float32{ox + sr.X + sr.W, sy}, 1.1, th.Muted)
			}
		}
	}

	// 5. Inline Untie math expressions aligned strictly to each line's typographic baseline.
	if len(ps.built.mathByRune) > 0 {
		for li := range lay.Lines {
			line := &lay.Lines[li]
			for gi := range line.Glyphs {
				g := line.Glyphs[gi]
				if !g.Object {
					continue
				}
				cl := line.GlyphCluster(g)
				if obj, ok := ps.built.mathByRune[cl]; ok && obj.compiled != nil {
					mdmath.DrawBaseline(cv, obj.compiled, ox+g.X+1, oy+line.Baseline, mdmath.DrawOptions{
						Color:             obj.color,
						Dark:              ps.ctrl.dark,
						ShowDiagUnderline: true,
					})
				}
			}
		}
	}
}

func (ctrl *viewCtrl) renderRichInlines(
	c *ui.Ctx,
	inlines []ast.Inline,
	style text.Style,
	fg ui.Color,
	align text.Align,
	trailingCursor bool,
	a11y *ui.Access,
) {
	if len(inlines) == 0 {
		return
	}
	ps := ui.Use[inlineParagraphState](c, func(p *inlineParagraphState) {
		p.hoverDeco = -1
	})
	// If caller supplied a custom RenderMathInline hook and this inline run
	// contains inline math, use a baseline-aligned Wrap flow so custom nodes mount live.
	if ctrl.opts.RenderMathInline != nil && hasInlineMath(inlines) {
		ctrl.renderRichInlinesWithCustomMath(c, inlines, style, fg, align, trailingCursor, a11y)
		return
	}
	ps.ctrl = ctrl
	ps.ts = ctrl.ts
	ps.style = style
	ps.align = align
	ps.baseFg = fg
	ps.built = buildRichInlines(inlines, &ctrl.theme, style, fg, trailingCursor)
	ps.layout = nil
	if ps.hoverDeco >= len(ps.built.decos) {
		ps.hoverDeco = -1
	}

	node := ui.Custom(c, ps).W(ui.Fill).Ref(&ps.ref).Draw(ps.draw)
	if a11y != nil {
		node = node.Access(*a11y)
	} else if ps.built.plainText != "" {
		node = node.Access(ui.Access{
			Role:  input.RoleText,
			Label: strings.ReplaceAll(ps.built.plainText, "\uFFFC", "math"),
		})
	}
	if ps.built.hasLinks {
		node = node.Cursor(input.CursorPointer)
	}

	node = node.Input(ui.Input{
		OnPointerDown: func(ev *ui.InputEvent) {
			if ev.Button != 0 || ps.layout == nil {
				return
			}
			if idx := ps.decoAtPoint(ev.LocalX, ev.LocalY); idx >= 0 {
				return
			}
			pos := ps.layout.PositionAt(ev.LocalX, ev.LocalY).Index
			ps.dragging = true
			ps.selAnchor = pos
			ps.selStart = pos
			ps.selEnd = pos
			ctrl.clearSelection(ps)
			ev.SetCapture()
			ps.ref.RequestDraw()
		},
		OnPointerMove: func(ev *ui.InputEvent) {
			if ps.dragging && ps.layout != nil {
				pos := ps.layout.PositionAt(ev.LocalX, ev.LocalY).Index
				s, e := ps.selAnchor, pos
				if s > e {
					s, e = e, s
				}
				if s != ps.selStart || e != ps.selEnd {
					ps.selStart, ps.selEnd = s, e
					if e > s && e <= len(ps.built.runes) {
						ctrl.setSelection(ps, string(ps.built.runes[s:e]))
					} else {
						ctrl.setSelection(ps, "")
					}
					ps.ref.RequestDraw()
				}
				return
			}
			if ps.built.hasLinks {
				idx := ps.decoAtPoint(ev.LocalX, ev.LocalY)
				if idx != ps.hoverDeco {
					ps.hoverDeco = idx
					ps.ref.RequestDraw()
				}
			}
		},
		OnPointerUp: func(ev *ui.InputEvent) {
			if ps.dragging {
				ps.dragging = false
				ev.ReleaseCapture()
			}
		},
		OnPointerCancel: func(ev *ui.InputEvent) {
			if ps.dragging {
				ps.dragging = false
				ev.ReleaseCapture()
			}
		},
		OnPointerHover: func(entered bool, _ *ui.InputEvent) {
			if !entered && ps.hoverDeco != -1 {
				ps.hoverDeco = -1
				ps.ref.RequestDraw()
			}
		},
		OnClick: func(ev *ui.InputEvent) {
			idx := ps.decoAtPoint(ev.LocalX, ev.LocalY)
			if idx < 0 || idx >= len(ps.built.decos) {
				return
			}
			d := ps.built.decos[idx]
			switch d.kind {
			case decoLink:
				ctrl.handleLinkClick(d.href, d.title)
				ev.StopPropagation()
			case decoFootnoteRef:
				ctrl.scrollToSlug("fn-" + d.label)
				ev.StopPropagation()
			}
		},
	})
}

func hasInlineMath(inlines []ast.Inline) bool {
	found := false
	ast.WalkInlines(inlines, func(n ast.Inline) bool {
		if _, ok := n.(*ast.MathInline); ok {
			found = true
			return false
		}
		return !found
	})
	return found
}

// renderRichInlinesWithCustomMath handles the headless RenderMathInline override
// by flowing text segments and custom inline math nodes in a baseline-aligned Wrap.
func (ctrl *viewCtrl) renderRichInlinesWithCustomMath(
	c *ui.Ctx,
	inlines []ast.Inline,
	style text.Style,
	fg ui.Color,
	align text.Align,
	trailingCursor bool,
	a11y *ui.Access,
) {
	th := &ctrl.theme
	w := ui.Wrap(c).W(ui.Fill).Cross(ui.AlignBaseline).RowColGap(4, 2)
	if a11y != nil {
		w = w.Access(*a11y)
	}
	w.Body(func() {
		var seg []ast.Inline
		flush := func() {
			if len(seg) == 0 {
				return
			}
			txt := ast.PlainText(seg)
			if txt != "" {
				ui.Text(c, txt, style).Fg(fg)
			}
			seg = seg[:0]
		}
		for i, n := range inlines {
			if m, ok := n.(*ast.MathInline); ok {
				flush()
				ui.Key(c, i, func() {
					parts := &MathInlineParts{
						Node:      m,
						Tex:       m.Tex,
						Delimiter: m.Delimiter,
						Theme:     *th,
						Default: func(cc *ui.Ctx) {
							mdmath.Inline(cc, m.Tex,
								mdmath.WithFontSize(style.FontSize()*1.05),
								mdmath.WithColor(th.MathInk),
							)
						},
					}
					ctrl.opts.RenderMathInline(c, parts)
				})
				continue
			}
			seg = append(seg, n)
		}
		flush()
		if trailingCursor {
			ui.Text(c, "▍", style).Fg(th.Link)
		}
	})
}
