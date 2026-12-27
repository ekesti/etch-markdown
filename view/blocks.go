package view

import (
	"fmt"
	"math"
	"strings"

	"ekesti.dev/etch-markdown/ast"
	mdmath "ekesti.dev/etch-markdown/math"
	"ekesti.dev/etch/gfx/geom"
	"ekesti.dev/etch/gfx/svg"
	"ekesti.dev/etch/gfx/text"
	"ekesti.dev/etch/sys/input"
	"ekesti.dev/etch/ui"
)

func (ctrl *viewCtrl) proseStyle() text.Style {
	return text.Style{
		Family:     ctrl.theme.FontFamily,
		Size:       ctrl.theme.FontSize,
		LineHeight: ctrl.theme.LineHeight,
	}
}

func (ctrl *viewCtrl) renderBlock(c *ui.Ctx, blk ast.Block, listDepth int, trailingCursor bool) {
	if blk == nil {
		return
	}
	if ctrl.opts.RenderBlock != nil && ctrl.opts.RenderBlock(c, blk) {
		return
	}
	switch b := blk.(type) {
	case *ast.Heading:
		ctrl.renderHeading(c, b, trailingCursor)
	case *ast.Paragraph:
		ctrl.renderParagraph(c, b, ctrl.theme.Foreground, trailingCursor)
	case *ast.ThematicBreak:
		ctrl.renderThematicBreak(c)
	case *ast.CodeBlock:
		ctrl.renderCodeBlock(c, b)
	case *ast.MathBlock:
		ctrl.renderMathBlock(c, b)
	case *ast.Blockquote:
		ctrl.renderBlockquote(c, b, listDepth)
	case *ast.Callout:
		ctrl.renderCallout(c, b, listDepth)
	case *ast.List:
		ctrl.renderList(c, b, listDepth)
	case *ast.Table:
		ctrl.renderTable(c, b)
	case *ast.DefinitionList:
		ctrl.renderDefinitionList(c, b, listDepth)
	case *ast.FootnoteDef:
		// Footnote definitions are rendered together in the bottom footnotes section.
	case *ast.HTMLBlock:
		ctrl.renderHTMLBlock(c, b)
	}
}

func (ctrl *viewCtrl) renderFrontmatter(c *ui.Ctx, fm *ast.Frontmatter) {
	if fm == nil {
		return
	}
	th := &ctrl.theme
	renderDefault := func(cc *ui.Ctx) {
		expanded := ui.UseState(cc, false)
		formatLabel := strings.ToUpper(fm.Format.String())
		countLabel := fmt.Sprintf("%d fields", len(fm.Fields))
		if len(fm.Fields) == 1 {
			countLabel = "1 field"
		}
		ui.Col(cc).W(ui.Fill).Bg(th.Surface).Radius(8).
			Border(ui.Border{Width: 1, Color: th.Border}).Clip(ui.ClipRounded).
			Body(func() {
				ui.Scope(cc, func(sc *ui.Ctx) {
					isOpen := expanded.Get(sc)
					arrow := "▸"
					if isOpen {
						arrow = "▾"
					}
					ui.Row(sc).W(ui.Fill).PadXY(12, 7).Gap(8).Cross(ui.AlignCenter).
						Cursor(input.CursorPointer).
						Access(ui.Access{
							Role:  input.RoleDisclosure,
							Label: fmt.Sprintf("Frontmatter (%s, %s)", formatLabel, countLabel),
						}).
						OnClick(func(ev *ui.InputEvent) {
							expanded.Set(!isOpen)
							ev.StopPropagation()
						}).
						Body(func() {
							ui.Text(sc, arrow).FontSize(12).Fg(th.Muted)
							ui.Box(sc).PadXY(6, 2).Radius(4).Bg(th.InlineCodeBg).Body(func() {
								ui.Text(sc, formatLabel).FontSize(10.5).Weight(700).Fg(th.Link)
							})
							ui.Text(sc, "Metadata · "+countLabel).FontSize(12).Weight(500).Fg(th.Muted)
						})
					if isOpen && len(fm.Fields) > 0 {
						ui.Box(sc).W(ui.Fill).H(ui.Px(1)).Bg(th.Border)
						ui.Col(sc).W(ui.Fill).PadXY(12, 8).Gap(4).Body(func() {
							for i, field := range fm.Fields {
								ui.Key(sc, i, func() {
									ui.Row(sc).W(ui.Fill).Gap(10).Cross(ui.AlignStart).Body(func() {
										ui.Text(sc, field.Key+":").FontSize(12).Weight(600).Fg(th.Muted)
										ui.Text(sc, field.Value).FontSize(12).Fg(th.Foreground)
									})
								})
							}
						})
					}
				})
			})
	}

	if ctrl.opts.RenderFrontmatter != nil {
		ctrl.opts.RenderFrontmatter(c, &FrontmatterParts{
			Frontmatter: fm,
			Theme:       *th,
			Default:     renderDefault,
		})
		return
	}
	renderDefault(c)
}

func (ctrl *viewCtrl) renderHeading(c *ui.Ctx, h *ast.Heading, trailingCursor bool) {
	th := &ctrl.theme
	level := min(max(h.Level, 1), 6)
	plain := ast.PlainText(h.Children)
	slug := h.Slug
	if slug == "" {
		slug = ast.Slug(plain)
	}
	anchorRef := ctrl.anchorRef(slug)

	hStyle := text.Style{
		Family:     th.FontFamily,
		Size:       th.headingSize(level),
		Weight:     700,
		LineHeight: 1.28,
	}
	fg := th.Heading
	if level == 6 {
		fg = th.Muted
	}
	a11y := &ui.Access{
		Role:  input.RoleHeading,
		Level: level,
		Label: plain,
	}
	onClick := func() {
		if ctrl.opts.OnHeadingClick != nil {
			ctrl.opts.OnHeadingClick(slug)
		}
	}
	renderBody := func(cc *ui.Ctx) {
		ctrl.renderRichInlines(cc, h.Children, hStyle, fg, text.Start, trailingCursor, a11y)
	}

	topPad := float32(0)
	if !ctrl.opts.Compact {
		switch level {
		case 1:
			topPad = 6
		case 2:
			topPad = 8
		case 3:
			topPad = 4
		}
	}
	wrap := ui.Col(c).W(ui.Fill).PadTRBL(topPad, 0, 0, 0).Gap(6)
	if anchorRef != nil {
		wrap = wrap.Ref(anchorRef)
	}
	if ctrl.opts.OnHeadingClick != nil {
		wrap = wrap.Cursor(input.CursorPointer).OnClick(func(ev *ui.InputEvent) {
			onClick()
			ev.StopPropagation()
		})
	}
	wrap.Body(func() {
		if ctrl.opts.RenderHeading != nil {
			ctrl.opts.RenderHeading(c, &HeadingParts{
				Block:   h,
				Level:   level,
				Slug:    slug,
				Text:    plain,
				Theme:   *th,
				OnClick: onClick,
				Body:    renderBody,
			})
			return
		}
		renderBody(c)
		if !ctrl.opts.Compact && (level == 1 || level == 2) {
			ui.Box(c).W(ui.Fill).H(ui.Px(1)).Bg(th.Rule)
		}
	})
}

func (ctrl *viewCtrl) renderParagraph(c *ui.Ctx, p *ast.Paragraph, fg ui.Color, trailingCursor bool) {
	if len(p.Children) == 1 {
		if img, ok := p.Children[0].(*ast.Image); ok {
			ctrl.renderImageBlock(c, img)
			return
		}
	}
	ctrl.renderRichInlines(c, p.Children, ctrl.proseStyle(), fg, text.Start, trailingCursor, nil)
}

func (ctrl *viewCtrl) renderImageBlock(c *ui.Ctx, img *ast.Image) {
	th := &ctrl.theme
	src := ctrl.resolveURL(img.Dest)
	alt := img.Alt
	if alt == "" {
		alt = ast.PlainText(img.Children)
	}
	var resolved ImageSource
	var ok bool
	if ctrl.opts.ResolveImage != nil {
		resolved, ok = ctrl.opts.ResolveImage(src)
	}

	renderDefault := func(cc *ui.Ctx) {
		if ok && resolved.Valid() {
			w, h := resolved.Width, resolved.Height
			if w <= 0 {
				w = 320
			}
			if h <= 0 {
				h = 180
			}
			switch {
			case resolved.SVG != nil:
				ui.SVG(cc, resolved.SVG, ui.SVGOpts{
					Width:  w,
					Height: h,
					Alt:    alt,
				})
			case resolved.Image.Valid():
				ui.Image(cc, resolved.Image, ui.ImageOpts{
					Width:  w,
					Height: h,
					Radius: 6,
					Fit:    ui.ImageFitContain,
					Alt:    alt,
				})
			case resolved.Texture.Valid():
				ui.Texture(cc, resolved.Texture, ui.TextureOpts{
					Width:  w,
					Height: h,
					Radius: 6,
					Fit:    ui.ImageFitContain,
					Alt:    alt,
				})
			}
			return
		}
		label := alt
		if label == "" {
			label = src
		}
		if label == "" {
			label = "Image"
		}
		ui.Row(cc).PadXY(10, 7).Radius(6).Bg(th.Surface).
			Border(ui.Border{Width: 1, Color: th.Border}).Gap(6).Cross(ui.AlignCenter).
			Access(ui.Access{Role: input.RoleImage, Label: label}).
			Body(func() {
				ui.Text(cc, "🖼 "+label).FontSize(max(th.FontSize*0.86, 11.5)).Fg(th.Muted)
			})
	}

	if ctrl.opts.RenderImage != nil {
		ctrl.opts.RenderImage(c, &ImageParts{
			Node:     img,
			Src:      src,
			Alt:      alt,
			Title:    img.Title,
			Resolved: resolved,
			HasImage: ok && resolved.Valid(),
			Theme:    *th,
			Default:  renderDefault,
		})
		return
	}
	renderDefault(c)
}

func (ctrl *viewCtrl) renderThematicBreak(c *ui.Ctx) {
	padY := float32(6)
	if ctrl.opts.Compact {
		padY = 3
	}
	ui.Box(c).W(ui.Fill).PadXY(0, padY).
		Access(ui.Access{Role: input.RoleSeparator, Label: "Horizontal rule"}).
		Body(func() {
			ui.Box(c).W(ui.Fill).H(ui.Px(1)).Bg(ctrl.theme.Rule)
		})
}

func (ctrl *viewCtrl) renderMathBlock(c *ui.Ctx, m *ast.MathBlock) {
	th := &ctrl.theme
	fontSize := max(th.FontSize*1.28, 17)
	padX, padY := float32(14), float32(12)
	if ctrl.opts.Compact {
		fontSize = max(th.FontSize*1.15, 14)
		padX, padY = 8, 6
	}
	pal := mdmath.Palette{
		Ink:         th.MathInk,
		Error:       th.MathError,
		Placeholder: th.Muted,
		Background:  th.Background,
	}

	renderDefault := func(cc *ui.Ctx) {
		tex := m.Tex
		opts := []mdmath.Option{
			mdmath.WithFontSize(fontSize),
			mdmath.WithPalette(pal),
			mdmath.WithBg(th.MathBg),
			mdmath.WithRadius(8),
			mdmath.WithPadding(padX, padY),
			mdmath.WithAlign(mdmath.AlignCenter),
			mdmath.WithScrollable(true),
			mdmath.WithShowDiagnostics(true),
		}
		if m.Tag != "" {
			tex = strings.TrimSpace(strings.Replace(tex, `\tag{`+m.Tag+`}`, "", 1))
			opts = append(opts, mdmath.WithTag("("+m.Tag+")"))
		}
		mdmath.Block(cc, tex, opts...)
	}

	if ctrl.opts.RenderMathBlock != nil {
		ctrl.opts.RenderMathBlock(c, &MathBlockParts{
			Block:     m,
			Tex:       m.Tex,
			Tag:       m.Tag,
			Delimiter: m.Delimiter,
			Theme:     *th,
			Default:   renderDefault,
		})
		return
	}
	renderDefault(c)
}

func (ctrl *viewCtrl) renderBlockquote(c *ui.Ctx, bq *ast.Blockquote, listDepth int) {
	th := &ctrl.theme
	padY := float32(8)
	padL := float32(14)
	if ctrl.opts.Compact {
		padY = 4
		padL = 10
	}
	ui.Row(c).W(ui.Fill).Bg(th.QuoteBg).Radius(6).Clip(ui.ClipRounded).Body(func() {
		ui.Box(c).W(ui.Px(3.5)).H(ui.Fill).Bg(th.QuoteBar)
		ui.Col(c).W(ui.Fill).PadTRBL(padY, 12, padY, padL).Gap(th.blockGap() * 0.75).Body(func() {
			for i, child := range bq.Blocks {
				ui.Key(c, i, func() {
					if p, ok := child.(*ast.Paragraph); ok {
						ctrl.renderParagraph(c, p, th.QuoteFg, false)
						return
					}
					ctrl.renderBlock(c, child, listDepth, false)
				})
			}
		})
	})
}

func (ctrl *viewCtrl) renderCallout(c *ui.Ctx, co *ast.Callout, listDepth int) {
	th := &ctrl.theme
	accent := th.CalloutColor(co.Kind)
	title := strings.TrimSpace(co.Title)
	if title == "" {
		switch co.Kind {
		case ast.CalloutTip:
			title = "Tip"
		case ast.CalloutImportant:
			title = "Important"
		case ast.CalloutWarning:
			title = "Warning"
		case ast.CalloutCaution:
			title = "Caution"
		default:
			title = "Note"
		}
	}

	renderBody := func(cc *ui.Ctx) {
		ui.Col(cc).W(ui.Fill).Gap(th.blockGap() * 0.7).Body(func() {
			for i, child := range co.Blocks {
				ui.Key(cc, i, func() {
					ctrl.renderBlock(cc, child, listDepth, false)
				})
			}
		})
	}

	if ctrl.opts.RenderCallout != nil {
		ctrl.opts.RenderCallout(c, &CalloutParts{
			Block:  co,
			Kind:   co.Kind,
			Title:  title,
			Accent: accent,
			Theme:  *th,
			Body:   renderBody,
		})
		return
	}

	bgTint := withAlpha(accent, 0.085)
	if !ctrl.dark {
		bgTint = withAlpha(accent, 0.075)
	}
	borderTint := withAlpha(accent, 0.24)

	ui.Row(c).W(ui.Fill).Bg(bgTint).Radius(8).
		Border(ui.Border{Width: 1, Color: borderTint}).Clip(ui.ClipRounded).
		Access(ui.Access{Role: input.RoleRegion, Label: title + " callout"}).
		Body(func() {
			ui.Box(c).W(ui.Px(4)).H(ui.Fill).Bg(accent)
			ui.Col(c).W(ui.Fill).PadTRBL(10, 14, 10, 12).Gap(6).Body(func() {
				ui.Row(c).W(ui.Fill).Gap(7).Cross(ui.AlignCenter).Body(func() {
					drawCalloutIcon(c, co.Kind, accent)
					ui.Text(c, title).FontSize(max(th.FontSize*0.92, 12)).Weight(700).Fg(accent)
				})
				renderBody(c)
			})
		})
}

func drawCalloutIcon(c *ui.Ctx, kind ast.CalloutKind, accent ui.Color) {
	ui.Box(c).Size(ui.Px(16), ui.Px(16)).Draw(func(cv *ui.Canvas, r geom.RectF) {
		cx := float32(r.X + r.W*0.5)
		cy := float32(r.Y + r.H*0.5)
		rad := float32(min(r.W, r.H)*0.5 - 1)

		switch kind {
		case ast.CalloutWarning, ast.CalloutCaution:
			p := svg.WrapPath([]svg.PathCmd{
				{Op: svg.PathMove, X0: cx, Y0: cy - rad},
				{Op: svg.PathLine, X0: cx + rad, Y0: cy + rad*0.85},
				{Op: svg.PathLine, X0: cx - rad, Y0: cy + rad*0.85},
				{Op: svg.PathClose},
			})
			cv.StrokePath(p, svg.StrokeStyle{Width: 1.5, Join: svg.JoinRound}, accent)
			cv.Line([2]float32{cx, cy - rad*0.28}, [2]float32{cx, cy + rad*0.25}, 1.5, accent)
			cv.FillCircle(cx, cy+rad*0.54, 1.0, accent)

		case ast.CalloutTip:
			cv.Border(
				geom.RectF{X: float64(cx - rad), Y: float64(cy - rad), W: float64(rad * 2), H: float64(rad * 2)},
				[4]float32{rad, rad, rad, rad}, 1.5, accent,
			)
			p := svg.WrapPath([]svg.PathCmd{
				{Op: svg.PathMove, X0: cx - rad*0.42, Y0: cy + rad*0.04},
				{Op: svg.PathLine, X0: cx - rad*0.08, Y0: cy + rad*0.38},
				{Op: svg.PathLine, X0: cx + rad*0.46, Y0: cy - rad*0.32},
			})
			cv.StrokePath(p, svg.StrokeStyle{Width: 1.6, Cap: svg.CapRound, Join: svg.JoinRound}, accent)

		case ast.CalloutImportant:
			cv.Border(
				geom.RectF{X: float64(cx - rad), Y: float64(cy - rad), W: float64(rad * 2), H: float64(rad * 2)},
				[4]float32{rad, rad, rad, rad}, 1.5, accent,
			)
			cv.Line([2]float32{cx, cy - rad*0.44}, [2]float32{cx, cy + rad*0.14}, 1.6, accent)
			cv.FillCircle(cx, cy+rad*0.44, 1.0, accent)

		default: // NOTE
			cv.Border(
				geom.RectF{X: float64(cx - rad), Y: float64(cy - rad), W: float64(rad * 2), H: float64(rad * 2)},
				[4]float32{rad, rad, rad, rad}, 1.5, accent,
			)
			cv.FillCircle(cx, cy-rad*0.42, 1.0, accent)
			cv.Line([2]float32{cx, cy - rad*0.12}, [2]float32{cx, cy + rad*0.46}, 1.6, accent)
		}
	})
}

func (ctrl *viewCtrl) renderList(c *ui.Ctx, list *ast.List, depth int) {
	th := &ctrl.theme
	gap := th.itemGap()
	if !list.Tight {
		gap = max(gap*1.6, th.FontSize*0.5)
	}
	ui.Col(c).W(ui.Fill).Gap(gap).
		Access(ui.Access{Role: input.RoleList}).
		Body(func() {
			startNum := list.Start
			if startNum <= 0 {
				startNum = 1
			}
			for i, item := range list.Items {
				if item == nil {
					continue
				}
				idx := i
				ui.Key(c, idx, func() {
					ctrl.renderListItem(c, list, item, startNum+idx, depth)
				})
			}
		})
}

func (ctrl *viewCtrl) renderListItem(c *ui.Ctx, list *ast.List, item *ast.ListItem, num int, depth int) {
	th := &ctrl.theme
	lineH := th.FontSize * th.LineHeight
	markerW := float32(22)
	if list.Ordered && num >= 10 {
		markerW = 28
	}

	ui.Row(c).W(ui.Fill).Gap(6).Cross(ui.AlignStart).
		Access(ui.Access{Role: input.RoleListItem}).
		Body(func() {
			if item.Task {
				ctrl.renderTaskCheckbox(c, item, lineH)
			} else if list.Ordered {
				ui.Box(c).W(ui.Px(markerW)).H(ui.Px(lineH)).Align(ui.AlignEnd, ui.AlignCenter).Body(func() {
					ui.Text(c, fmt.Sprintf("%d.", num)).FontSize(th.FontSize * 0.92).Weight(500).Fg(th.Muted)
				})
			} else {
				ui.Box(c).W(ui.Px(18)).H(ui.Px(lineH)).Draw(func(cv *ui.Canvas, r geom.RectF) {
					cx := float32(r.X + r.W*0.52)
					cy := float32(r.Y + r.H*0.50)
					switch depth % 3 {
					case 0:
						cv.FillCircle(cx, cy, 2.7, th.Muted)
					case 1:
						cv.Border(
							geom.RectF{X: float64(cx - 2.8), Y: float64(cy - 2.8), W: 5.6, H: 5.6},
							[4]float32{2.8, 2.8, 2.8, 2.8}, 1.3, th.Muted,
						)
					default:
						cv.FillRoundedRect(
							geom.RectF{X: float64(cx - 2.4), Y: float64(cy - 2.4), W: 4.8, H: 4.8},
							[4]float32{1, 1, 1, 1}, th.Muted,
						)
					}
				})
			}

			ui.Col(c).W(ui.Fill).Gap(th.itemGap()).Body(func() {
				for bi, blk := range item.Blocks {
					ui.Key(c, bi, func() {
						ctrl.renderBlock(c, blk, depth+1, false)
					})
				}
			})
		})
}

func (ctrl *viewCtrl) renderTaskCheckbox(c *ui.Ctx, item *ast.ListItem, lineH float32) {
	th := &ctrl.theme
	checkedState := ui.UseState(c, ctrl.taskChecked(item.TaskIndex, item.Checked))
	// Sync when source document changed checkbox externally.
	expected := ctrl.taskChecked(item.TaskIndex, item.Checked)
	if checkedState.Peek() != expected {
		checkedState.Set(expected)
	}

	ui.Scope(c, func(sc *ui.Ctx) {
		checked := checkedState.Get(sc)
		states := input.AccessStates(0)
		if checked {
			states |= input.AccessChecked
		}
		label := "Task item"
		if len(item.Blocks) > 0 {
			if txt := strings.TrimSpace(ast.BlockPlainText(item.Blocks[0])); txt != "" {
				label = txt
			}
		}
		boxTopPad := max((lineH-16)*0.5, 0)
		ui.Box(sc).W(ui.Px(20)).H(ui.Px(max(lineH, 18))).
			PadTRBL(boxTopPad, 0, 0, 2).
			Cursor(input.CursorPointer).
			TestID(fmt.Sprintf("md-task-%d", item.TaskIndex)).
			Access(ui.Access{
				Role:   input.RoleCheckBox,
				Label:  label,
				States: states,
			}).
			OnClick(func(ev *ui.InputEvent) {
				next := ctrl.toggleTask(item.TaskIndex, item.Checked)
				checkedState.Set(next)
				ev.StopPropagation()
			}).
			Body(func() {
				ui.Box(sc).Size(ui.Px(16), ui.Px(16)).Draw(func(cv *ui.Canvas, r geom.RectF) {
					radii := [4]float32{4, 4, 4, 4}
					if checked {
						cv.FillRoundedRect(r, radii, th.CheckboxCheckedBg)
						x0 := float32(r.X)
						y0 := float32(r.Y)
						w := float32(r.W)
						h := float32(r.H)
						p := svg.WrapPath([]svg.PathCmd{
							{Op: svg.PathMove, X0: x0 + w*0.24, Y0: y0 + h*0.52},
							{Op: svg.PathLine, X0: x0 + w*0.43, Y0: y0 + h*0.72},
							{Op: svg.PathLine, X0: x0 + w*0.78, Y0: y0 + h*0.30},
						})
						cv.StrokePath(p, svg.StrokeStyle{Width: 1.9, Cap: svg.CapRound, Join: svg.JoinRound}, th.CheckboxCheckFg)
					} else {
						cv.FillRoundedRect(r, radii, th.CheckboxBg)
						cv.Border(r, radii, 1.3, th.CheckboxBorder)
					}
				})
			})
	})
}

func (ctrl *viewCtrl) renderTable(c *ui.Ctx, tbl *ast.Table) {
	th := &ctrl.theme
	renderDefault := func(cc *ui.Ctx) {
		hScroll := ui.Use[ui.ScrollState](cc)
		colCount := len(tbl.Header.Cells)
		for _, r := range tbl.Rows {
			if len(r.Cells) > colCount {
				colCount = len(r.Cells)
			}
		}
		if colCount == 0 {
			return
		}

		// Measure natural per-column widths using TextSystem so columns align cleanly.
		colWidths := make([]float32, colCount)
		headerStyle := text.Style{
			Family:     th.FontFamily,
			Size:       th.FontSize * 0.92,
			Weight:     700,
			LineHeight: th.LineHeight,
		}
		cellStyle := text.Style{
			Family:     th.FontFamily,
			Size:       th.FontSize * 0.92,
			LineHeight: th.LineHeight,
		}
		padX := float32(12)
		padY := float32(8)
		if ctrl.opts.Compact {
			padX = 8
			padY = 5
		}
		measureCell := func(cell ast.TableCell, st text.Style) float32 {
			txt := ast.PlainText(cell.Children)
			if txt == "" {
				return 48
			}
			if ctrl.ts != nil {
				w, _, _, _ := ctrl.ts.Measure(text.Params{
					Text:   txt,
					Style:  st,
					NoWrap: true,
				})
				return min(max(float32(math.Ceil(float64(w)))+padX*2+12, 64), 300)
			}
			return min(max(float32(len(txt))*st.FontSize()*0.55+padX*2, 64), 300)
		}
		for ci, cell := range tbl.Header.Cells {
			colWidths[ci] = max(colWidths[ci], measureCell(cell, headerStyle))
		}
		for _, row := range tbl.Rows {
			for ci, cell := range row.Cells {
				if ci < colCount {
					colWidths[ci] = max(colWidths[ci], measureCell(cell, cellStyle))
				}
			}
		}
		totalTableW := float32(0)
		for ci := range colWidths {
			if colWidths[ci] < 64 {
				colWidths[ci] = 64
			}
			totalTableW += colWidths[ci]
		}
		if colCount > 1 {
			totalTableW += float32(colCount - 1)
		}
		// Account for 1px left + 1px right outer border (BorderInside).
		totalTableW += 2

		cellAlign := func(col int, cell ast.TableCell) text.Align {
			al := cell.Align
			if al == ast.AlignNone && col < len(tbl.Aligns) {
				al = tbl.Aligns[col]
			}
			switch al {
			case ast.AlignCenter:
				return text.Center
			case ast.AlignRight:
				return text.Right
			default:
				return text.Start
			}
		}

		ui.Box(cc).W(ui.Fill).Scroll(ui.ScrollOpts{
			Axes:  ui.ScrollHorizontal,
			State: hScroll,
		}).Body(func() {
			ui.Col(cc).W(ui.Px(totalTableW)).MinW(ui.Fill).Radius(8).
				Border(ui.Border{Width: 1, Color: th.TableBorder}).Clip(ui.ClipRounded).
				Access(ui.Access{
					Role:     input.RoleTable,
					RowCount: len(tbl.Rows) + 1,
					ColCount: colCount,
				}).
				Body(func() {
					// Header row.
					ui.Row(cc).W(ui.Fill).Bg(th.TableHeaderBg).
						Access(ui.Access{Role: input.RoleRow, RowIndex: 0}).
						Body(func() {
							for ci := range colCount {
								ui.Key(cc, ci, func() {
									var cell ast.TableCell
									if ci < len(tbl.Header.Cells) {
										cell = tbl.Header.Cells[ci]
									}
									if ci > 0 {
										ui.Box(cc).W(ui.Px(1)).H(ui.Fill).Bg(th.TableBorder)
									}
									ui.Box(cc).W(ui.Px(colWidths[ci])).PadXY(padX, padY).
										Access(ui.Access{
											Role:     input.RoleColumnHeader,
											RowIndex: 0,
											ColIndex: ci,
											Label:    ast.PlainText(cell.Children),
										}).
										Body(func() {
											ctrl.renderRichInlines(cc, cell.Children, headerStyle, th.Heading, cellAlign(ci, cell), false, nil)
										})
								})
							}
						})
					// Body rows.
					for ri, row := range tbl.Rows {
						ui.Key(cc, ri, func() {
							ui.Box(cc).W(ui.Fill).H(ui.Px(1)).Bg(th.TableBorder)
							rNode := ui.Row(cc).W(ui.Fill).
								Access(ui.Access{Role: input.RoleRow, RowIndex: ri + 1})
							if ri%2 == 1 {
								rNode = rNode.Bg(th.TableStripeBg)
							}
							rNode.Body(func() {
								for ci := range colCount {
									ui.Key(cc, ci, func() {
										var cell ast.TableCell
										if ci < len(row.Cells) {
											cell = row.Cells[ci]
										}
										if ci > 0 {
											ui.Box(cc).W(ui.Px(1)).H(ui.Fill).Bg(th.TableBorder)
										}
										ui.Box(cc).W(ui.Px(colWidths[ci])).PadXY(padX, padY).
											Access(ui.Access{
												Role:     input.RoleCell,
												RowIndex: ri + 1,
												ColIndex: ci,
												Label:    ast.PlainText(cell.Children),
											}).
											Body(func() {
												ctrl.renderRichInlines(cc, cell.Children, cellStyle, th.Foreground, cellAlign(ci, cell), false, nil)
											})
									})
								}
							})
						})
					}
				})
		})
	}

	if ctrl.opts.RenderTable != nil {
		ctrl.opts.RenderTable(c, &TableParts{
			Block:   tbl,
			Theme:   *th,
			Default: renderDefault,
		})
		return
	}
	renderDefault(c)
}

func (ctrl *viewCtrl) renderDefinitionList(c *ui.Ctx, dl *ast.DefinitionList, listDepth int) {
	th := &ctrl.theme
	termStyle := text.Style{
		Family:     th.FontFamily,
		Size:       th.FontSize,
		Weight:     700,
		LineHeight: th.LineHeight,
	}
	ui.Col(c).W(ui.Fill).Gap(th.blockGap() * 0.8).Body(func() {
		for i, item := range dl.Items {
			ui.Key(c, i, func() {
				ui.Col(c).W(ui.Fill).Gap(4).Body(func() {
					ctrl.renderRichInlines(c, item.Term, termStyle, th.Heading, text.Start, false, nil)
					for di, defBlocks := range item.Definitions {
						ui.Key(c, di, func() {
							ui.Col(c).W(ui.Fill).PadTRBL(0, 0, 0, 18).Gap(th.itemGap()).Body(func() {
								for bi, blk := range defBlocks {
									ui.Key(c, bi, func() {
										ctrl.renderBlock(c, blk, listDepth+1, false)
									})
								}
							})
						})
					}
				})
			})
		}
	})
}

func (ctrl *viewCtrl) renderFootnotesSection(c *ui.Ctx, doc *ast.Document) {
	if doc == nil || len(doc.FootnoteOrder) == 0 {
		return
	}
	th := &ctrl.theme
	ui.Col(c).W(ui.Fill).PadTRBL(8, 0, 0, 0).Gap(8).
		Access(ui.Access{Role: input.RoleRegion, Label: "Footnotes"}).
		Body(func() {
			ui.Box(c).W(ui.Fill).H(ui.Px(1)).Bg(th.Rule)
			ui.Text(c, "Footnotes").FontSize(max(th.FontSize*0.84, 11.5)).Weight(600).Fg(th.Muted)
			for i, label := range doc.FootnoteOrder {
				def := doc.Footnotes[label]
				if def == nil {
					continue
				}
				idx := i + 1
				if def.Index > 0 {
					idx = def.Index
				}
				fnLabel := label
				anchorRef := ctrl.anchorRef("fn-" + fnLabel)
				backlink := func() {
					ctrl.setScrollTop()
				}
				renderBody := func(cc *ui.Ctx) {
					ui.Col(cc).W(ui.Fill).Gap(4).Body(func() {
						for bi, blk := range def.Blocks {
							ui.Key(cc, bi, func() {
								if p, ok := blk.(*ast.Paragraph); ok {
									st := ctrl.proseStyle()
									st.Size = max(th.FontSize*0.88, 12)
									ctrl.renderRichInlines(cc, p.Children, st, th.Muted, text.Start, false, nil)
									return
								}
								ctrl.renderBlock(cc, blk, 0, false)
							})
						}
					})
				}

				ui.Key(c, fnLabel, func() {
					row := ui.Row(c).W(ui.Fill).Gap(8).Cross(ui.AlignStart)
					if anchorRef != nil {
						row = row.Ref(anchorRef)
					}
					row.Body(func() {
						if ctrl.opts.RenderFootnote != nil {
							ctrl.opts.RenderFootnote(c, &FootnoteParts{
								Def:      def,
								Label:    fnLabel,
								Index:    idx,
								Theme:    *th,
								Backlink: backlink,
								Body:     renderBody,
							})
							return
						}
						ui.Text(c, fmt.Sprintf("[%d]", idx)).
							FontSize(max(th.FontSize*0.84, 11.5)).Weight(600).Fg(th.Link)
						ui.Col(c).W(ui.Fill).Body(func() {
							renderBody(c)
						})
						ui.Box(c).PadXY(5, 2).Radius(4).Cursor(input.CursorPointer).
							Access(ui.Access{Role: input.RoleButton, Label: fmt.Sprintf("Back from footnote %d", idx)}).
							OnClick(func(ev *ui.InputEvent) {
								backlink()
								ev.StopPropagation()
							}).
							Body(func() {
								ui.Text(c, "↩").FontSize(12).Fg(th.Link)
							})
					})
				})
			}
		})
}

func (ctrl *viewCtrl) setScrollTop() {
	if ctrl.scroll != nil && !ctrl.opts.DisableScroll {
		sx, _ := ctrl.scroll.Offset()
		ctrl.scroll.ScrollTo(sx, 0)
	}
}

func (ctrl *viewCtrl) renderHTMLBlock(c *ui.Ctx, hb *ast.HTMLBlock) {
	if ctrl.opts.RenderHTMLBlock != nil {
		if ctrl.opts.RenderHTMLBlock(c, hb.Raw) {
			return
		}
	}
	trimmed := strings.TrimSpace(hb.Raw)
	if trimmed == "" || (strings.HasPrefix(trimmed, "<!--") && strings.HasSuffix(trimmed, "-->")) {
		return
	}
	th := &ctrl.theme
	ui.Box(c).W(ui.Fill).PadXY(10, 6).Radius(6).Bg(th.Surface).
		Border(ui.Border{Width: 1, Color: th.Border}).
		Body(func() {
			ui.Text(c, trimmed, text.Style{
				Family:     th.CodeFontFamily,
				Size:       max(th.codeFontSize()*0.94, 11),
				LineHeight: 1.4,
			}).Fg(th.Muted)
		})
}
