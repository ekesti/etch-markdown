package view

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"ekesti.dev/etch"
	"ekesti.dev/etch-markdown/ast"
	"ekesti.dev/etch/gfx/geom"
	"ekesti.dev/etch/gfx/text"
	"ekesti.dev/etch/sys/clipboard"
	"ekesti.dev/etch/sys/input"
	"ekesti.dev/etch/ui"
	"ekesti.dev/limn"
	"ekesti.dev/limn/lang"
)

type highlightedCodeCache struct {
	lang       string
	code       string
	themeHash  uint64
	lines      []string
	lineSpans  [][]ui.TextColorSpan
	maxLineLen int
}

func (hc *highlightedCodeCache) sync(langName, code string, th *Theme, themeHash uint64) {
	if hc.lang == langName && hc.code == code && hc.themeHash == themeHash && hc.lines != nil {
		return
	}
	hc.lang = langName
	hc.code = code
	hc.themeHash = themeHash

	trimmed := strings.TrimSuffix(code, "\n")
	if trimmed == "" {
		hc.lines = []string{""}
		hc.lineSpans = [][]ui.TextColorSpan{nil}
		hc.maxLineLen = 0
		return
	}
	hc.lines = strings.Split(trimmed, "\n")
	hc.lineSpans = make([][]ui.TextColorSpan, len(hc.lines))
	hc.maxLineLen = 0
	for _, ln := range hc.lines {
		if n := utf8.RuneCountInString(ln); n > hc.maxLineLen {
			hc.maxLineLen = n
		}
	}

	reg := lang.All()
	key := strings.ToLower(strings.TrimSpace(langName))
	var grammar *limn.Grammar
	if key != "" && key != "text" && key != "plain" && key != "txt" {
		grammar = reg.Lookup(key)
	}
	if grammar == nil {
		return
	}
	toks := limn.Tokenize(trimmed, grammar, reg)
	split := limn.SplitLines(trimmed, toks)
	lineStartByte := 0
	for i, lineStr := range hc.lines {
		if i < len(split) && len(split[i]) > 0 && len(lineStr) > 0 {
			spans := make([]ui.TextColorSpan, 0, len(split[i]))
			// Map line-local byte offsets to rune offsets in one linear scan.
			byteIdx := 0
			runeIdx := 0
			advanceTo := func(targetByte int) int {
				if targetByte > len(lineStr) {
					targetByte = len(lineStr)
				}
				for byteIdx < targetByte {
					_, sz := utf8.DecodeRuneInString(lineStr[byteIdx:])
					if sz <= 0 {
						break
					}
					byteIdx += sz
					runeIdx++
				}
				return runeIdx
			}
			for _, tk := range split[i] {
				if tk.Kind == limn.Plain {
					continue
				}
				relStart := int(tk.Start) - lineStartByte
				relEnd := int(tk.End) - lineStartByte
				if relStart < 0 {
					relStart = 0
				}
				if relEnd > len(lineStr) {
					relEnd = len(lineStr)
				}
				if relEnd <= relStart {
					continue
				}
				rs := advanceTo(relStart)
				re := advanceTo(relEnd)
				if re > rs {
					spans = append(spans, ui.TextColorSpan{
						Start: rs,
						End:   re,
						Color: th.TokenColor(tk.Kind),
					})
				}
			}
			hc.lineSpans[i] = spans
		}
		lineStartByte += len(lineStr) + 1
	}
}

type codeCanvasLayout struct {
	ts       *text.System
	cache    *highlightedCodeCache
	style    text.Style
	wrap     bool
	padX     float32
	padY     float32
	layouts  []*text.Layout
	lineYs   []float32
	totalW   float32
	totalH   float32
	lastW    float32
	lastHash uint64
	lastCode string
}

func (cl *codeCanvasLayout) buildLayouts(availW float32) {
	if cl.ts == nil || cl.cache == nil {
		cl.totalW = cl.padX * 2
		cl.totalH = cl.padY * 2
		return
	}
	wrapW := float32(0)
	if cl.wrap && availW > cl.padX*2 && availW < 1e6 {
		wrapW = max(availW-cl.padX*2, 40)
	}
	if cl.layouts != nil && cl.lastW == wrapW && cl.lastHash == cl.cache.themeHash && cl.lastCode == cl.cache.code {
		return
	}
	cl.lastW = wrapW
	cl.lastHash = cl.cache.themeHash
	cl.lastCode = cl.cache.code

	n := len(cl.cache.lines)
	if cap(cl.layouts) < n {
		cl.layouts = make([]*text.Layout, n)
		cl.lineYs = make([]float32, n)
	} else {
		cl.layouts = cl.layouts[:n]
		cl.lineYs = cl.lineYs[:n]
	}

	lineH := cl.style.FontSize() * cl.style.LineHeight
	if lineH <= 0 {
		lineH = cl.style.FontSize() * 1.48
	}
	var maxW float32
	y := cl.padY
	for i, ln := range cl.cache.lines {
		cl.lineYs[i] = y
		if ln == "" {
			cl.layouts[i] = nil
			y += lineH
			continue
		}
		p := text.Params{
			Text:       ln,
			Style:      cl.style,
			NoWrap:     !cl.wrap || wrapW <= 0,
			Width:      wrapW,
			KeepSpaces: true,
		}
		lay := cl.ts.Layout(p)
		cl.layouts[i] = lay
		if lay != nil {
			if lay.Width > maxW {
				maxW = lay.Width
			}
			y += max(lay.Height, lineH)
		} else {
			y += lineH
		}
	}
	cl.totalW = float32(math.Ceil(float64(maxW + cl.padX*2)))
	cl.totalH = float32(math.Ceil(float64(y + cl.padY)))
}

func (cl *codeCanvasLayout) Measure(_ *ui.LayoutCtx, avail ui.Constraints) ui.Size2D {
	maxW := avail.MaxW
	if maxW <= 0 || maxW > 1e6 {
		maxW = 0
	}
	cl.buildLayouts(maxW)
	w := cl.totalW
	if cl.wrap && maxW > 0 {
		w = maxW
	} else if avail.MinW > w {
		w = avail.MinW
	}
	return ui.Size2D{W: w, H: max(cl.totalH, cl.padY*2+14)}
}

func (cl *codeCanvasLayout) Arrange(_ *ui.LayoutCtx, final ui.Size2D) {
	cl.buildLayouts(final.W)
}

func (ctrl *viewCtrl) renderCodeBlock(c *ui.Ctx, b *ast.CodeBlock) {
	th := &ctrl.theme
	cache := ui.Use[highlightedCodeCache](c)
	cache.sync(b.Lang, b.Code, th, ctrl.themeHash)

	copied := ui.UseState(c, false)
	copyFn := func() {
		if etch.App.IsReady() {
			func() { defer func() { _ = recover() }(); _ = clipboard.WriteText(b.Code) }()
		}
		copied.Set(true)
		if ctrl.opts.OnCopyCode != nil {
			ctrl.opts.OnCopyCode(b.Lang, b.Code)
		}
	}

	renderBody := func(cc *ui.Ctx) {
		ctrl.renderCodeBlockBody(cc, b, cache)
	}

	if ctrl.opts.CodeBlockView != nil {
		parts := &CodeBlockParts{
			Block: b,
			Lang:  b.Lang,
			Info:  b.Info,
			Meta:  b.Meta,
			Code:  b.Code,
			Theme: *th,
			Copy:  copyFn,
			Body:  renderBody,
		}
		ctrl.opts.CodeBlockView(c, parts)
		return
	}

	if ctrl.opts.Compact {
		ui.Box(c).W(ui.Fill).Bg(th.CodeBackground).Radius(6).
			Border(ui.Border{Width: 1, Color: th.CodeBorder}).Clip(ui.ClipRounded).
			Body(func() {
				renderBody(c)
			})
		return
	}

	langLabel := strings.TrimSpace(b.Lang)
	if langLabel == "" {
		langLabel = "text"
	}

	ui.Col(c).W(ui.Fill).Bg(th.CodeBackground).Radius(8).
		Border(ui.Border{Width: 1, Color: th.CodeBorder}).Clip(ui.ClipRounded).
		Access(ui.Access{Role: input.RoleRegion, Label: fmt.Sprintf("Code block (%s)", langLabel)}).
		Body(func() {
			// Header bar with language badge + copy action.
			ui.Row(c).W(ui.Fill).PadXY(12, 6).Bg(th.CodeHeaderBg).
				Border(ui.Border{Width: 0, Color: th.CodeBorder}).
				Cross(ui.AlignCenter).
				Body(func() {
					ui.Text(c, strings.ToLower(langLabel)).
						FontSize(max(th.FontSize*0.78, 11)).
						Weight(600).
						Fg(th.Muted)
					ui.Spacer(c)
					ui.Scope(c, func(sc *ui.Ctx) {
						isCopied := copied.Get(sc)
						label := "Copy"
						fg := th.Muted
						if isCopied {
							label = "Copied"
							fg = th.CalloutTip
						}
						ui.Box(sc).PadXY(8, 3).Radius(5).
							Border(ui.Border{Width: 1, Color: th.CodeBorder}).
							Cursor(input.CursorPointer).
							Access(ui.Access{Role: input.RoleButton, Label: "Copy code"}).
							OnClick(func(ev *ui.InputEvent) {
								copyFn()
								ev.StopPropagation()
							}).
							Body(func() {
								ui.Text(sc, label).FontSize(max(th.FontSize*0.76, 11)).Weight(500).Fg(fg)
							})
					})
				})
			// Subtle 1px divider between header and code body.
			ui.Box(c).W(ui.Fill).H(ui.Px(1)).Bg(th.CodeBorder)
			renderBody(c)
		})
}

func (ctrl *viewCtrl) renderCodeBlockBody(c *ui.Ctx, b *ast.CodeBlock, cache *highlightedCodeCache) {
	th := &ctrl.theme
	pad := th.codeBlockPad()
	codeStyle := text.Style{
		Family:     th.CodeFontFamily,
		Size:       th.codeFontSize(),
		LineHeight: th.CodeLineHeight,
		TabSize:    4,
	}
	cl := ui.Use[codeCanvasLayout](c)
	hScroll := ui.Use[ui.ScrollState](c)
	cl.ts = ctrl.ts
	cl.cache = cache
	cl.style = codeStyle
	cl.wrap = ctrl.opts.WrapCode
	cl.padX = pad
	cl.padY = max(pad*0.8, 6)

	drawCode := func(cv *ui.Canvas, rect geom.RectF) {
		if rect.W <= 0 || rect.H <= 0 {
			return
		}
		cv.PushClip(rect)
		defer cv.PopClip()
		baseX := float32(rect.X) + cl.padX
		baseY := float32(rect.Y)
		defaultFg := th.CodeForeground
		if defaultFg.IsZero() {
			defaultFg = th.Foreground
		}
		for i, lay := range cl.layouts {
			if lay == nil {
				continue
			}
			ly := baseY + cl.lineYs[i]
			var spans []ui.TextColorSpan
			if i < len(cache.lineSpans) {
				spans = cache.lineSpans[i]
			}
			cv.DrawTextColored(baseX, ly, lay, defaultFg, spans)
		}
	}

	if ctrl.opts.WrapCode {
		ui.Custom(c, cl).W(ui.Fill).Draw(drawCode)
		return
	}

	ui.Box(c).W(ui.Fill).Scroll(ui.ScrollOpts{
		Axes:  ui.ScrollHorizontal,
		State: hScroll,
	}).Body(func() {
		ui.Custom(c, cl).MinW(ui.Fill).Draw(drawCode)
	})
}
