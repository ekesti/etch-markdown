package math

import (
	"strings"

	"ekesti.dev/etch/gfx/geom"
	"ekesti.dev/etch/kit/overlay"
	"ekesti.dev/etch/sys/input"
	"ekesti.dev/etch/ui"
	"github.com/caelyreth/untie"
)

// ComponentOptions configures high-level Etch UI math components (Block and Inline).
type ComponentOptions struct {
	// Engine selects the math Engine to use. Nil uses DefaultEngine().
	Engine *Engine
	// Dialect selects TeX (default) or Typst.
	Dialect Dialect
	// FontSize in DIPs. Zero defaults to DefaultDisplayFontSize for Block and
	// DefaultInlineFontSize for Inline.
	FontSize float32
	// Color overrides the primary ink color when non-zero.
	Color ui.Color
	// Palette overrides semantic paint colors. Unset fields adapt to c.Env().Dark.
	Palette Palette
	// Align controls horizontal placement in Block (default AlignCenter).
	Align Align
	// PadX and PadY set inner horizontal/vertical padding in DIPs.
	// Negative values disable padding; zero uses sensible component defaults.
	PadX, PadY float32
	hasPad     bool
	// Bg paints an optional background fill behind the math container.
	Bg ui.Color
	// Radius sets the corner radius for Bg / clipping.
	Radius float32
	// MaxWidth enables Untie display line wrapping inside Block when positive.
	MaxWidth float32
	// Scrollable enables horizontal L1 scrolling in Block when the equation is
	// wider than its container. Nil defaults to true.
	Scrollable *bool
	// ScrollState optionally supplies an external L1 ScrollState for Block.
	ScrollState *ui.ScrollState
	// Tag renders an optional right-aligned equation number or label (e.g. "(1)")
	// next to a Block formula.
	Tag string
	// ErrorBg overrides the background fill of fatal error fallback pills.
	ErrorBg ui.Color
	// ShowDiagnostics highlights recoverable diagnostic error spans and attaches
	// a hover/focus diagnostic tooltip when errors are present.
	ShowDiagnostics bool
	// TestID attaches an Etch TestID for uitest queries.
	TestID string
}

// Option mutates ComponentOptions for Block or Inline.
type Option func(*ComponentOptions)

// WithComponentOptions replaces the base ComponentOptions struct.
func WithComponentOptions(opts ComponentOptions) Option {
	return func(dst *ComponentOptions) {
		*dst = opts
	}
}

// WithEngine sets a custom Engine.
func WithEngine(engine *Engine) Option {
	return func(o *ComponentOptions) { o.Engine = engine }
}

// WithDialect selects TeX or Typst syntax.
func WithDialect(dialect Dialect) Option {
	return func(o *ComponentOptions) { o.Dialect = dialect }
}

// WithFontSize sets the formula em size in DIPs.
func WithFontSize(size float32) Option {
	return func(o *ComponentOptions) { o.FontSize = size }
}

// WithColor overrides the formula foreground ink color.
func WithColor(col ui.Color) Option {
	return func(o *ComponentOptions) { o.Color = col }
}

// WithPalette sets the semantic color palette.
func WithPalette(pal Palette) Option {
	return func(o *ComponentOptions) { o.Palette = pal }
}

// WithAlign sets horizontal alignment for Block (AlignStart, AlignCenter, AlignEnd).
func WithAlign(align Align) Option {
	return func(o *ComponentOptions) { o.Align = align }
}

// WithPadding sets horizontal and vertical padding around the formula in DIPs.
func WithPadding(x, y float32) Option {
	return func(o *ComponentOptions) {
		o.PadX = max(0, x)
		o.PadY = max(0, y)
		o.hasPad = true
	}
}

// WithBg sets an optional background color on the math container.
func WithBg(col ui.Color) Option {
	return func(o *ComponentOptions) { o.Bg = col }
}

// WithRadius sets the corner radius on the math container.
func WithRadius(radius float32) Option {
	return func(o *ComponentOptions) { o.Radius = max(0, radius) }
}

// WithMaxWidth enables Untie display-mode line wrapping at width DIPs in Block.
func WithMaxWidth(width float32) Option {
	return func(o *ComponentOptions) { o.MaxWidth = width }
}

// WithScrollable toggles horizontal scrolling for wide equations in Block.
func WithScrollable(scrollable bool) Option {
	return func(o *ComponentOptions) { o.Scrollable = &scrollable }
}

// WithScrollState binds an external L1 ScrollState to Block's horizontal scrollport.
func WithScrollState(state *ui.ScrollState) Option {
	return func(o *ComponentOptions) { o.ScrollState = state }
}

// WithTag displays a right-aligned equation tag or number (e.g. "(1)") in Block.
func WithTag(tag string) Option {
	return func(o *ComponentOptions) { o.Tag = tag }
}

// WithErrorBg sets the background color for fatal error fallback pills.
func WithErrorBg(col ui.Color) Option {
	return func(o *ComponentOptions) { o.ErrorBg = col }
}

// WithShowDiagnostics enables diagnostic underlines and hover tooltips on errors.
func WithShowDiagnostics(show bool) Option {
	return func(o *ComponentOptions) { o.ShowDiagnostics = show }
}

// WithTestID attaches an Etch TestID to the rendered math node.
func WithTestID(id string) Option {
	return func(o *ComponentOptions) { o.TestID = id }
}

// Block renders a display math formula ($$...$$) as a full-width Etch node.
//
// By default the formula is horizontally centered, adapts automatically to
// dark/light mode from c.Env().Dark, enables L1 horizontal scrolling when wider
// than its container (zero L2 rebuilds during scroll), supports an optional
// right-aligned equation tag, exposes semantic accessibility speech via
// input.RoleImage, and recovers gracefully from malformed TeX without panicking.
func Block(c *ui.Ctx, tex string, opts ...Option) ui.Node {
	cfg := ComponentOptions{
		Align:           AlignCenter,
		ShowDiagnostics: true,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if !cfg.hasPad {
		cfg.PadX = 12
		cfg.PadY = 10
	}

	dark := c.Env().Dark
	pal := resolvePalette(cfg.Palette, cfg.Color, dark)
	bgForContrast := cfg.Bg
	if bgForContrast.IsZero() {
		bgForContrast = pal.Background
	}

	style := buildComponentLayoutStyle(ModeDisplay, cfg, bgForContrast)
	compiled := compileWithOptionalEngine(cfg.Engine, tex, ModeDisplay, style)

	// Always call ui.Use unconditionally so dynamically toggling WithScrollable
	// or WithScrollState never shifts Etch hook slots.
	defaultScroll := ui.Use[ui.ScrollState](c)
	scrollable := true
	if cfg.Scrollable != nil {
		scrollable = *cfg.Scrollable
	}
	scrollState := cfg.ScrollState
	if scrollable && scrollState == nil {
		scrollState = defaultScroll
	}

	outer := ui.Row(c).W(ui.Fill).Align(ui.AlignStart, ui.AlignCenter)
	if cfg.PadX > 0 || cfg.PadY > 0 {
		outer = outer.PadXY(cfg.PadX, cfg.PadY)
	}
	if !cfg.Bg.IsZero() {
		outer = outer.Bg(cfg.Bg)
	}
	if cfg.Radius > 0 {
		outer = outer.Radius(cfg.Radius).Clip(ui.ClipRounded)
	}
	if cfg.TestID != "" {
		outer = outer.TestID(cfg.TestID)
	}

	if compiled.box == nil {
		return outer.Body(func() {
			renderErrorFallback(c, tex, compiled.errorText, cfg, pal, dark, true)
		})
	}

	tag := strings.TrimSpace(cfg.Tag)
	mainAlign := toUIAlign(cfg.Align)
	formulaW := max(float32(1), float32(compiled.bounds.W)+2)
	formulaH := max(float32(1), float32(compiled.bounds.H)+2)
	drawOpts := DrawOptions{
		Palette:           pal,
		Dark:              dark,
		Align:             AlignCenter,
		Padding:           1,
		ShowDiagUnderline: cfg.ShowDiagnostics,
	}
	access := buildMathAccess(tex, compiled, cfg.TestID)

	return outer.Body(func() {
		contentSlot := ui.Row(c).W(ui.Flex(1)).MinW(ui.Px(0)).Align(mainAlign, ui.AlignCenter)
		contentSlot.Body(func() {
			if scrollable {
				// W(formulaW) + MaxW(100%) + Shrink(1) lets the scrollport hug narrow
				// formulas so outer AlignCenter centers them on Frame 1, while clamping
				// wide formulas to the container width for native L1 horizontal scroll!
				ui.Box(c).
					W(ui.Px(formulaW)).
					MaxW(ui.Pct(1)).
					Shrink(1).
					H(ui.Px(formulaH)).
					Scroll(ui.ScrollOpts{
						Axes:  ui.ScrollHorizontal,
						State: scrollState,
					}).
					Body(func() {
						renderMathCanvas(c, compiled, formulaW, formulaH, drawOpts, access, cfg.ShowDiagnostics, pal, dark)
					})
			} else {
				drawOptsFit := drawOpts
				drawOptsFit.Fit = true
				drawOptsFit.Clip = true
				ui.Box(c).
					W(ui.Px(formulaW)).
					MaxW(ui.Pct(1)).
					Shrink(1).
					H(ui.Px(formulaH)).
					Access(access).
					Draw(func(cv *ui.Canvas, rect geom.RectF) {
						Draw(cv, compiled, rect, drawOptsFit)
					})
			}
		})

		if tag != "" {
			tagSize := max(float32(12), compiled.fontSize*0.78)
			ui.Box(c).PadTRBL(0, 0, 0, 12).Body(func() {
				ui.Text(c, tag).
					FontSize(tagSize).
					Fg(pal.Placeholder).
					NoWrap()
			})
		}
	})
}

// Inline renders an inline math formula ($...$) as a standalone sized Etch node
// whose height equals Ascent + Descent.
//
// For flowing multi-line paragraphs where inline math must wrap seamlessly with
// surrounding prose on the exact text baseline, use Engine.Compile + Metrics()
// with gfx/text.Span{ObjectWidth, ObjectHeight, ObjectDescent} and DrawBaseline.
func Inline(c *ui.Ctx, tex string, opts ...Option) ui.Node {
	cfg := ComponentOptions{
		Align:           AlignStart,
		ShowDiagnostics: true,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	dark := c.Env().Dark
	pal := resolvePalette(cfg.Palette, cfg.Color, dark)
	bgForContrast := cfg.Bg
	if bgForContrast.IsZero() {
		bgForContrast = pal.Background
	}

	style := buildComponentLayoutStyle(ModeInline, cfg, bgForContrast)
	style.IncludeOverflow = true
	compiled := compileWithOptionalEngine(cfg.Engine, tex, ModeInline, style)

	if compiled.box == nil {
		return renderErrorFallback(c, tex, compiled.errorText, cfg, pal, dark, false)
	}

	m := compiled.metrics
	padX := max(float32(0), cfg.PadX)
	padY := max(float32(0), cfg.PadY)
	w := max(float32(1), m.Width+2*padX)
	h := max(float32(1), m.Height+2*padY)
	drawOpts := DrawOptions{
		Palette:           pal,
		Dark:              dark,
		ShowDiagUnderline: cfg.ShowDiagnostics,
	}
	access := buildMathAccess(tex, compiled, cfg.TestID)

	node := ui.Box(c).Size(ui.Px(w), ui.Px(h)).Access(access)
	if !cfg.Bg.IsZero() {
		node = node.Bg(cfg.Bg)
	}
	if cfg.Radius > 0 {
		node = node.Radius(cfg.Radius).Clip(ui.ClipRounded)
	}
	if cfg.TestID != "" {
		node = node.TestID(cfg.TestID)
	}

	originOffsetX := padX - float32(compiled.bounds.X)
	baselineOffsetY := padY + m.Ascent
	node.Draw(func(cv *ui.Canvas, rect geom.RectF) {
		DrawBaseline(cv, compiled, float32(rect.X)+originOffsetX, float32(rect.Y)+baselineOffsetY, drawOpts)
	})
	return node
}

func renderMathCanvas(
	c *ui.Ctx,
	compiled *Compiled,
	w, h float32,
	drawOpts DrawOptions,
	access ui.Access,
	showDiagnostics bool,
	pal Palette,
	dark bool,
) {
	if showDiagnostics && compiled.hasErrors && compiled.errorText != "" {
		ui.Key(c, "math-diag-tooltip", func() {
			overlay.Tooltip(c,
				func(c *ui.Ctx, trigger ui.Node) {
					trigger.Size(ui.Px(w), ui.Px(h)).Access(access).Draw(func(cv *ui.Canvas, rect geom.RectF) {
						Draw(cv, compiled, rect, drawOpts)
					})
				},
				func(c *ui.Ctx, tip ui.Node, _ overlay.OverlayState) {
					tipBg := ui.Hex(0x1E293B)
					tipFg := ui.Hex(0xFCA5A5)
					if !dark {
						tipBg = ui.Hex(0xFEF2F2)
						tipFg = ui.Hex(0x991B1B)
					}
					tip.PadXY(8, 5).Radius(6).Bg(tipBg).
						Border(ui.Stroke(1, pal.Error.WithAlpha(0.5))).
						Body(func() {
							ui.Text(c, compiled.errorText).FontSize(11).Fg(tipFg)
						})
				},
			)
		})
		return
	}
	ui.Box(c).
		Size(ui.Px(w), ui.Px(h)).
		Access(access).
		Draw(func(cv *ui.Canvas, rect geom.RectF) {
			Draw(cv, compiled, rect, drawOpts)
		})
}

func renderErrorFallback(
	c *ui.Ctx,
	tex, errText string,
	cfg ComponentOptions,
	pal Palette,
	dark bool,
	isBlock bool,
) ui.Node {
	bg := cfg.ErrorBg
	if bg.IsZero() {
		if dark {
			bg = ui.HexA(0x7F1D1D44)
		} else {
			bg = ui.Hex(0xFEF2F2)
		}
	}
	displaySrc := strings.TrimSpace(tex)
	if displaySrc == "" {
		displaySrc = "(empty math)"
	}
	fontSize := normalizeFontSize(ModeInline, cfg.FontSize)
	if isBlock && cfg.FontSize <= 0 {
		fontSize = 13
	}

	box := ui.Col(c).Gap(4).PadXY(8, 5).Radius(6).Bg(bg).
		Border(ui.Stroke(1, pal.Error.WithAlpha(0.45))).
		Access(ui.Access{
			Role:        input.RoleImage,
			Label:       "Math render error: " + displaySrc,
			Value:       tex,
			Description: errText,
			TestID:      cfg.TestID,
		})
	if isBlock {
		box = box.W(ui.Fill)
	}
	if cfg.TestID != "" && !isBlock {
		box = box.TestID(cfg.TestID)
	}
	return box.Body(func() {
		ui.Text(c, displaySrc).
			TextStyle(ui.TextStyle{Family: "monospace", Size: fontSize}).
			Fg(pal.Error)
		if isBlock && errText != "" {
			ui.Text(c, errText).FontSize(11).Fg(pal.Placeholder)
		}
	})
}

func buildComponentLayoutStyle(mode Mode, cfg ComponentOptions, bg ui.Color) LayoutStyle {
	style := LayoutStyle{
		Dialect:     cfg.Dialect,
		FontSize:    cfg.FontSize,
		MaxWidth:    cfg.MaxWidth,
		Align:       cfg.Align,
		GenerateAlt: true,
	}
	if !bg.IsZero() {
		_, _, _, a := bg.RGBA()
		if a >= 0.99 {
			style.ColorPolicy = untie.ColorPolicy{
				Mode:        untie.ColorAdjustContrast,
				Background:  colorToUntieRGBA(bg),
				MinContrast: untie.DefaultMinContrast,
			}
		}
	}
	if mode == ModeInline {
		style.MaxWidth = 0
		style.Align = AlignStart
	}
	return style
}

func compileWithOptionalEngine(eng *Engine, tex string, mode Mode, style LayoutStyle) *Compiled {
	if eng != nil {
		return eng.Compile(tex, mode, style)
	}
	return Compile(tex, mode, style)
}

func buildMathAccess(tex string, compiled *Compiled, testID string) ui.Access {
	label := strings.TrimSpace(compiled.alt.Speech)
	if label == "" {
		label = strings.TrimSpace(compiled.alt.Text)
	}
	if label == "" {
		label = tex
	}
	return ui.Access{
		Role:        input.RoleImage,
		Label:       label,
		Value:       tex,
		Description: compiled.errorText,
		TestID:      testID,
	}
}

func toUIAlign(a Align) ui.Align {
	switch a {
	case AlignStart:
		return ui.AlignStart
	case AlignEnd:
		return ui.AlignEnd
	default:
		return ui.AlignCenter
	}
}
