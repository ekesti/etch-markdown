package view

import (
	"hash/fnv"

	"ekesti.dev/etch-markdown/ast"
	"ekesti.dev/etch-markdown/parser"
	"ekesti.dev/etch/sys/input"
	"ekesti.dev/etch/ui"
)

// Markdown parses src (memoizing the parse result while src is unchanged) and
// renders the rich Markdown document as an Etch node.
func Markdown(c *ui.Ctx, src string, opts ...Options) ui.Node {
	ctrl := ui.Use[viewCtrl](c)
	if ctrl.cachedDoc == nil || ctrl.cachedSrc != src {
		ctrl.cachedSrc = src
		ctrl.cachedDoc = parser.Parse(src)
	}
	return renderDocumentWithCtrl(c, ctrl, ctrl.cachedDoc, opts...)
}

// Document renders a pre-parsed *ast.Document (such as output from parser.Parse
// or parser.StreamParser) as an Etch node with per-block ui.Memo isolation.
func Document(c *ui.Ctx, doc *ast.Document, opts ...Options) ui.Node {
	ctrl := ui.Use[viewCtrl](c)
	return renderDocumentWithCtrl(c, ctrl, doc, opts...)
}

type blockMemoProps struct {
	ctrl       *viewCtrl
	index      int
	hash       uint64
	themeHash  uint64
	compact    bool
	wrapCode   bool
	tailCursor bool
	hooksMask  uint32
	rev        uint64
}

func renderMemoBlock(c *ui.Ctx, p blockMemoProps) {
	p.ctrl.mu.RLock()
	doc := p.ctrl.doc
	p.ctrl.mu.RUnlock()
	if doc == nil || p.index < 0 || p.index >= len(doc.Blocks) {
		return
	}
	p.ctrl.renderBlock(c, doc.Blocks[p.index], 0, p.tailCursor)
}

type frontmatterMemoProps struct {
	ctrl      *viewCtrl
	hash      uint64
	themeHash uint64
	compact   bool
	hasHook   bool
	rev       uint64
}

func renderMemoFrontmatter(c *ui.Ctx, p frontmatterMemoProps) {
	p.ctrl.mu.RLock()
	doc := p.ctrl.doc
	p.ctrl.mu.RUnlock()
	if doc == nil || doc.Frontmatter == nil {
		return
	}
	p.ctrl.renderFrontmatter(c, doc.Frontmatter)
}

type footnotesMemoProps struct {
	ctrl      *viewCtrl
	hash      uint64
	themeHash uint64
	compact   bool
	hasHook   bool
	rev       uint64
}

func renderMemoFootnotes(c *ui.Ctx, p footnotesMemoProps) {
	p.ctrl.mu.RLock()
	doc := p.ctrl.doc
	p.ctrl.mu.RUnlock()
	if doc == nil || len(doc.FootnoteOrder) == 0 {
		return
	}
	p.ctrl.renderFootnotesSection(c, doc)
}

func optionsHooksMask(o *Options) uint32 {
	var m uint32
	if o.CodeBlockView != nil {
		m |= 1 << 0
	}
	if o.RenderMathBlock != nil {
		m |= 1 << 1
	}
	if o.RenderMathInline != nil {
		m |= 1 << 2
	}
	if o.RenderCallout != nil {
		m |= 1 << 3
	}
	if o.RenderTable != nil {
		m |= 1 << 4
	}
	if o.RenderHeading != nil {
		m |= 1 << 5
	}
	if o.RenderImage != nil {
		m |= 1 << 6
	}
	if o.RenderFrontmatter != nil {
		m |= 1 << 7
	}
	if o.RenderFootnote != nil {
		m |= 1 << 8
	}
	if o.RenderHTMLBlock != nil {
		m |= 1 << 9
	}
	if o.ResolveImage != nil {
		m |= 1 << 10
	}
	if o.RenderBlock != nil {
		m |= 1 << 11
	}
	return m
}

func hashFrontmatter(fm *ast.Frontmatter) uint64 {
	if fm == nil {
		return 0
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte{byte(fm.Format)})
	_, _ = h.Write([]byte(fm.Raw))
	return h.Sum64()
}

func hashFootnotes(doc *ast.Document) uint64 {
	if doc == nil || len(doc.FootnoteOrder) == 0 {
		return 0
	}
	h := fnv.New64a()
	for _, label := range doc.FootnoteOrder {
		_, _ = h.Write([]byte(label))
		_, _ = h.Write([]byte{0})
		if def := doc.Footnotes[label]; def != nil {
			bh := ast.HashBlock(def)
			_, _ = h.Write([]byte{
				byte(bh), byte(bh >> 8), byte(bh >> 16), byte(bh >> 24),
				byte(bh >> 32), byte(bh >> 40), byte(bh >> 48), byte(bh >> 56),
			})
		}
	}
	return h.Sum64()
}

func renderDocumentWithCtrl(c *ui.Ctx, ctrl *viewCtrl, doc *ast.Document, opts ...Options) ui.Node {
	var o Options
	if len(opts) > 0 {
		o = opts[0]
	}
	dark := c.Env().Dark
	ctrl.sync(doc, o, c.TextSystem(), dark)
	rev := ctrl.rev.Get(c)
	th := &ctrl.theme
	hooksMask := optionsHooksMask(&o)

	pad := ui.EdgeXY(24, 20)
	if o.Compact {
		pad = ui.EdgeXY(4, 4)
	}
	if o.HasPadding {
		pad = o.Padding
	}

	renderInner := func() {
		col := ui.Col(c).W(ui.Fill).Pad(pad).Gap(th.blockGap()).Ref(&ctrl.contentRef)
		if o.MaxContentWidth > 0 {
			col = col.MaxW(ui.Px(o.MaxContentWidth))
		}
		col.Body(func() {
			if doc == nil {
				return
			}
			if doc.Frontmatter != nil {
				ui.Key(c, "md-frontmatter", func() {
					ui.Memo(c, frontmatterMemoProps{
						ctrl:      ctrl,
						hash:      hashFrontmatter(doc.Frontmatter),
						themeHash: ctrl.themeHash,
						compact:   o.Compact,
						hasHook:   o.RenderFrontmatter != nil,
						rev:       rev,
					}, renderMemoFrontmatter)
				})
			}
			nBlocks := len(doc.Blocks)
			for i := range nBlocks {
				if _, isFN := doc.Blocks[i].(*ast.FootnoteDef); isFN {
					continue
				}
				tailCursor := o.Streaming && i == nBlocks-1 && i >= doc.StableCount
				key := doc.BlockKey(i)
				ui.Key(c, i, func() {
					ui.Memo(c, blockMemoProps{
						ctrl:       ctrl,
						index:      i,
						hash:       key,
						themeHash:  ctrl.themeHash,
						compact:    o.Compact,
						wrapCode:   o.WrapCode,
						tailCursor: tailCursor,
						hooksMask:  hooksMask,
						rev:        rev,
					}, renderMemoBlock)
				})
			}
			if len(doc.FootnoteOrder) > 0 {
				ui.Key(c, "md-footnotes", func() {
					ui.Memo(c, footnotesMemoProps{
						ctrl:      ctrl,
						hash:      hashFootnotes(doc),
						themeHash: ctrl.themeHash,
						compact:   o.Compact,
						hasHook:   o.RenderFootnote != nil,
						rev:       rev,
					}, renderMemoFootnotes)
				})
			}
		})
	}

	if o.DisableScroll {
		root := ui.Col(c).W(ui.Fill).Cross(ui.AlignCenter).
			Access(ui.Access{Role: input.RoleArticle, Label: "Markdown document"})
		if !o.Compact {
			root = root.Bg(th.Background)
		}
		if o.TestID != "" {
			root = root.TestID(o.TestID)
		}
		return root.Body(renderInner)
	}

	root := ui.Box(c).Fill().Bg(th.Background).
		Scroll(ui.ScrollOpts{
			Axes:  ui.ScrollVertical,
			State: ctrl.scroll,
		}).
		Access(ui.Access{Role: input.RoleArticle, Label: "Markdown document"})
	if o.TestID != "" {
		root = root.TestID(o.TestID)
	}
	return root.Body(func() {
		ui.Col(c).W(ui.Fill).Cross(ui.AlignCenter).Body(renderInner)
	})
}
