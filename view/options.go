package view

import (
	"ekesti.dev/etch-markdown/ast"
	"ekesti.dev/etch/gfx/gpu"
	"ekesti.dev/etch/gfx/svg"
	"ekesti.dev/etch/ui"
)

// ImageSource wraps any GPU-uploaded Etch image, external texture, or parsed SVG
// document returned by Options.ResolveImage.
type ImageSource struct {
	Image   gpu.ImageHandle
	Texture gpu.TextureHandle
	SVG     *svg.Doc
	Width   float32
	Height  float32
}

// Valid reports whether s contains a renderable image, texture, or SVG handle.
func (s ImageSource) Valid() bool {
	return s.Image.Valid() || s.Texture.Valid() || s.SVG != nil
}

// Options configures Markdown document rendering, interactivity, and headless
// part overrides. All fields have sensible zero-value defaults.
type Options struct {
	// Theme overrides default typography, colors, and Limn syntax token colors.
	// Zero fields adapt automatically to c.Env().Dark.
	Theme Theme

	// Controller binds imperative scroll, TOC heading, selection, and refresh controls.
	Controller *Controller

	// Scroll attaches an optional external L1 ui.ScrollState when DisableScroll is false.
	Scroll *ui.ScrollState

	// DisableScroll omits the outer vertical ui.Scroll wrapper so the Markdown
	// view can be embedded inside an ancestor scroll container (such as a hover
	// popover or custom document tab).
	DisableScroll bool

	// Compact enables denser typography and tighter block spacing tailored for
	// LSP hover tooltips, quick-help panels, and inline cards.
	Compact bool

	// Streaming enables flicker-free incremental streaming behavior (appending a
	// subtle streaming indicator to the active tail block while keeping completed
	// leading blocks memoized).
	Streaming bool

	// WrapCode wraps long lines inside code blocks instead of scrolling horizontally.
	WrapCode bool

	// ShareSelection enables cross-block document selection tracking readable via
	// Controller.SelectedText().
	ShareSelection bool

	// BaseURL resolves relative links and image URLs when non-empty.
	BaseURL string

	// MaxContentWidth optionally constrains prose width in DIPs (0 fills container).
	MaxContentWidth float32

	// Padding overrides outer document padding when HasPadding is true.
	Padding    ui.Edge
	HasPadding bool

	// TestID assigns a test identifier to the root Markdown view node.
	TestID string

	// Interaction callbacks.
	OnLinkClick      func(href, title string)
	OnCheckboxToggle func(idx int, checked bool)
	OnCopyCode       func(lang, code string)
	OnHeadingClick   func(slug string)
	ResolveImage     func(src string) (ImageSource, bool)

	// Headless part render overrides. Any nil hook falls back to the built-in
	// accessible, theme-aware renderer.
	CodeBlockView     func(c *ui.Ctx, p *CodeBlockParts)
	RenderMathBlock   func(c *ui.Ctx, p *MathBlockParts)
	RenderMathInline  func(c *ui.Ctx, p *MathInlineParts)
	RenderCallout     func(c *ui.Ctx, p *CalloutParts)
	RenderTable       func(c *ui.Ctx, p *TableParts)
	RenderHeading     func(c *ui.Ctx, p *HeadingParts)
	RenderImage       func(c *ui.Ctx, p *ImageParts)
	RenderFrontmatter func(c *ui.Ctx, p *FrontmatterParts)
	RenderFootnote    func(c *ui.Ctx, p *FootnoteParts)
	RenderHTMLBlock   func(c *ui.Ctx, raw string) bool
	// RenderBlock intercepts any AST block before built-in dispatch; return true
	// when handled (enabling rich HTML/custom block bridges such as See's mdhtml).
	RenderBlock func(c *ui.Ctx, blk ast.Block) bool
}

// CodeBlockParts is passed to Options.CodeBlockView for headless code block customization.
type CodeBlockParts struct {
	Block *ast.CodeBlock
	Lang  string
	Info  string
	Meta  string
	Code  string
	Theme Theme
	Copy  func()
	// Body renders the Limn syntax-highlighted code canvas without outer header chrome.
	Body func(c *ui.Ctx)
}

// MathBlockParts is passed to Options.RenderMathBlock for headless display math customization.
type MathBlockParts struct {
	Block     *ast.MathBlock
	Tex       string
	Tag       string
	Delimiter string
	Theme     Theme
	// Default renders the built-in Untie display math block.
	Default func(c *ui.Ctx)
}

// MathInlineParts is passed to Options.RenderMathInline for inline math fallback/customization.
type MathInlineParts struct {
	Node      *ast.MathInline
	Tex       string
	Delimiter string
	Theme     Theme
	// Default renders the built-in Untie inline math component.
	Default func(c *ui.Ctx)
}

// CalloutParts is passed to Options.RenderCallout for headless GitHub alert customization.
type CalloutParts struct {
	Block  *ast.Callout
	Kind   ast.CalloutKind
	Title  string
	Accent ui.Color
	Theme  Theme
	// Body renders the callout's child Markdown blocks.
	Body func(c *ui.Ctx)
}

// TableParts is passed to Options.RenderTable for headless GFM table customization.
type TableParts struct {
	Block *ast.Table
	Theme Theme
	// Default renders the built-in aligned, zebra-striped scrollable table.
	Default func(c *ui.Ctx)
}

// HeadingParts is passed to Options.RenderHeading for headless heading customization.
type HeadingParts struct {
	Block   *ast.Heading
	Level   int
	Slug    string
	Text    string
	Theme   Theme
	OnClick func()
	// Body renders the heading's styled rich inline content.
	Body func(c *ui.Ctx)
}

// ImageParts is passed to Options.RenderImage for headless image customization.
type ImageParts struct {
	Node     *ast.Image
	Src      string
	Alt      string
	Title    string
	Resolved ImageSource
	HasImage bool
	Theme    Theme
	// Default renders the built-in resolved image or alt fallback card.
	Default func(c *ui.Ctx)
}

// FrontmatterParts is passed to Options.RenderFrontmatter for headless frontmatter customization.
type FrontmatterParts struct {
	Frontmatter *ast.Frontmatter
	Theme       Theme
	// Default renders the built-in collapsible metadata badge.
	Default func(c *ui.Ctx)
}

// FootnoteParts is passed to Options.RenderFootnote for headless footnote item customization.
type FootnoteParts struct {
	Def      *ast.FootnoteDef
	Label    string
	Index    int
	Theme    Theme
	Backlink func()
	// Body renders the footnote definition's child blocks.
	Body func(c *ui.Ctx)
}
