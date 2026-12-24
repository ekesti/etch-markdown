package math

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"strings"
	"sync"

	"ekesti.dev/etch/gfx/geom"
	"ekesti.dev/etch/gfx/svg"
	"ekesti.dev/etch/ui"
	"github.com/caelyreth/untie"
	"github.com/caelyreth/untie/fontsource"
	"github.com/caelyreth/untie/render"
)

// Mode selects inline or display math layout.
type Mode = untie.Mode

const (
	// ModeInline lays out compact math aligned with surrounding prose baselines.
	ModeInline Mode = untie.Inline
	// ModeDisplay lays out full-size centered display equations.
	ModeDisplay Mode = untie.Display
)

// Dialect selects the input math syntax (TeX or Typst).
type Dialect = untie.Dialect

const (
	// TeX selects LaTeX/TeX math syntax (default).
	TeX Dialect = untie.TeX
	// Typst selects Typst math syntax.
	Typst Dialect = untie.Typst
)

// Align selects horizontal alignment within a constrained display frame or rect.
type Align = untie.Align

const (
	AlignStart  Align = untie.AlignStart
	AlignCenter Align = untie.AlignCenter
	AlignEnd    Align = untie.AlignEnd
)

const (
	// DefaultInlineFontSize is the fallback font size in DIPs for inline math.
	DefaultInlineFontSize float32 = 16
	// DefaultDisplayFontSize is the fallback font size in DIPs for display math.
	DefaultDisplayFontSize float32 = 20
)

// Palette maps Untie's semantic paint roles to concrete Etch colors.
// Zero-valued color fields fall back to DefaultLightPalette or DefaultDarkPalette.
type Palette struct {
	// Ink is the primary formula foreground color (untie.RoleInk).
	Ink ui.Color
	// Error highlights syntax errors and recovery markers (untie.RoleError).
	Error ui.Color
	// Placeholder paints missing-glyph placeholder boxes (untie.RolePlaceholder).
	Placeholder ui.Color
	// Background is an optional opaque background color. When set with alpha=1,
	// components can automatically request WCAG AA contrast adjustment for
	// authored \color{...} expressions.
	Background ui.Color
}

// DefaultDarkPalette returns a high-contrast palette tuned for dark surfaces.
func DefaultDarkPalette() Palette {
	return Palette{
		Ink:         ui.Hex(0xE6EDF3),
		Error:       ui.Hex(0xF87171),
		Placeholder: ui.Hex(0x94A3B8),
		Background:  ui.Hex(0x0D1117),
	}
}

// DefaultLightPalette returns a high-contrast palette tuned for light surfaces.
func DefaultLightPalette() Palette {
	return Palette{
		Ink:         ui.Hex(0x1F2328),
		Error:       ui.Hex(0xDC2626),
		Placeholder: ui.Hex(0x64748B),
		Background:  ui.Hex(0xFFFFFF),
	}
}

// PaletteForDark returns DefaultDarkPalette when dark is true and
// DefaultLightPalette otherwise.
func PaletteForDark(dark bool) Palette {
	if dark {
		return DefaultDarkPalette()
	}
	return DefaultLightPalette()
}

func resolvePalette(p Palette, colorOverride ui.Color, dark bool) Palette {
	base := PaletteForDark(dark)
	if p.Ink.IsZero() {
		p.Ink = base.Ink
	}
	if !colorOverride.IsZero() {
		p.Ink = colorOverride
	}
	if p.Error.IsZero() {
		p.Error = base.Error
	}
	if p.Placeholder.IsZero() {
		p.Placeholder = base.Placeholder
	}
	return p
}

// Metrics describes baseline-relative formula dimensions in DIPs.
//
// Width, Ascent, and Descent map directly to Etch's gfx/text.Span fields
// ObjectWidth, ObjectHeight, and ObjectDescent for flowing U+FFFC inline math.
type Metrics struct {
	Width      float32
	Ascent     float32
	Descent    float32
	Height     float32
	AxisHeight float32
	Overflow   float32
	Italic     float32
}

// LayoutStyle configures layout and caching for a single Compile or Measure call.
type LayoutStyle struct {
	// Dialect overrides the Engine's default dialect when non-zero.
	Dialect Dialect
	// FontSize is the formula em size in DIPs. Zero uses DefaultInlineFontSize
	// for Inline mode and DefaultDisplayFontSize for Display mode.
	FontSize float32
	// MaxWidth enables Untie display-mode line wrapping when positive.
	MaxWidth float32
	// Align positions wrapped display lines within MaxWidth.
	Align Align
	// ColorPolicy controls resolution of explicit authored \color{...} paints.
	ColorPolicy untie.ColorPolicy
	// PixelGrid enables conservative device-pixel snapping for thin rules.
	PixelGrid untie.PixelGrid
	// GenerateAlt requests semantic speech/text accessibility descriptions.
	GenerateAlt bool
	// IncludeOverflow expands Metrics Width/Ascent/Descent to include Untie's
	// certified ink overflow bounds.
	IncludeOverflow bool
}

type compiledItem struct {
	isRule bool
	paint  untie.Paint
	rect   geom.RectF // Box coordinates for rules
	path   svg.Path   // Pre-compiled glyph outline in DIPs around local (0, 0)
	atX    float32    // Box-coordinate glyph origin X
	atY    float32    // Box-coordinate glyph origin Y
}

// Compiled is an immutable, cached, draw-ready formula produced by Engine.Compile.
// It is safe for concurrent reads across frames and draws with zero allocations.
type Compiled struct {
	source      string
	dialect     Dialect
	mode        Mode
	fontSize    float32
	box         *untie.Box
	metrics     Metrics
	bounds      geom.RectF
	items       []compiledItem
	diagnostics []untie.Diagnostic
	alt         untie.Alt
	hasErrors   bool
	errorText   string
	fatalErr    error
}

// Metrics returns the formula's baseline-relative dimensions in DIPs.
func (c *Compiled) Metrics() Metrics {
	if c == nil {
		return Metrics{}
	}
	return c.metrics
}

// Box returns the underlying immutable Untie display box, or nil if fatal
// layout failure prevented box construction. Callers must not mutate it.
func (c *Compiled) Box() *untie.Box {
	if c == nil {
		return nil
	}
	return c.box
}

// Alt returns the semantic accessibility description when generated.
func (c *Compiled) Alt() untie.Alt {
	if c == nil {
		return untie.Alt{}
	}
	return c.alt.Clone()
}

// Diagnostics returns a defensive copy of parse and layout diagnostics.
func (c *Compiled) Diagnostics() []untie.Diagnostic {
	if c == nil || len(c.diagnostics) == 0 {
		return nil
	}
	out := make([]untie.Diagnostic, len(c.diagnostics))
	for i, d := range c.diagnostics {
		out[i] = d.Clone()
	}
	return out
}

// HasErrors reports whether parsing or layout produced at least one error.
// Recoverable errors still yield a drawable Box.
func (c *Compiled) HasErrors() bool {
	if c == nil {
		return false
	}
	return c.hasErrors || c.fatalErr != nil
}

// Source returns the original input source string.
func (c *Compiled) Source() string {
	if c == nil {
		return ""
	}
	return c.source
}

// Mode returns ModeInline or ModeDisplay.
func (c *Compiled) Mode() Mode {
	if c == nil {
		return ModeInline
	}
	return c.mode
}

// ErrorText returns a concise, human-readable summary of error diagnostics
// suitable for tooltips or fallback captions, or empty when error-free.
func (c *Compiled) ErrorText() string {
	if c == nil {
		return ""
	}
	return c.errorText
}

// EngineOption configures a math Engine constructed with NewEngine.
type EngineOption func(*engineConfig)

type engineConfig struct {
	fonts          *untie.FontSet
	fontBytes      []byte
	fontOpts       []untie.FontOption
	fontFS         fs.FS
	fontPath       string
	fontFSOpts     []untie.FontOption
	fontSourceFS   fs.FS
	fontSourceCfg  *fontsource.Config
	dialect        Dialect
	cacheCapacity  int
	cacheSet       bool
	limits         untie.Limits
	parseOptions   untie.ParseOptions
	recovery       untie.RecoveryMode
	recoverySet    bool
	parseCacheSize int
}

// WithFontSet uses a caller-prepared Untie FontSet.
func WithFontSet(fonts *untie.FontSet) EngineOption {
	return func(cfg *engineConfig) {
		cfg.fonts = fonts
		cfg.fontBytes = nil
		cfg.fontFS = nil
		cfg.fontSourceFS = nil
		cfg.fontSourceCfg = nil
	}
}

// WithFontBytes loads a math font from raw SFNT/OTF/TTF/TTC bytes.
func WithFontBytes(data []byte, opts ...untie.FontOption) EngineOption {
	return func(cfg *engineConfig) {
		cfg.fonts = nil
		cfg.fontBytes = data
		cfg.fontOpts = append([]untie.FontOption(nil), opts...)
		cfg.fontFS = nil
		cfg.fontSourceFS = nil
		cfg.fontSourceCfg = nil
	}
}

// WithFontFS loads a math font from fsys at path using untie/fontsource.
func WithFontFS(fsys fs.FS, path string, opts ...untie.FontOption) EngineOption {
	return func(cfg *engineConfig) {
		cfg.fonts = nil
		cfg.fontBytes = nil
		cfg.fontFS = fsys
		cfg.fontPath = path
		cfg.fontFSOpts = append([]untie.FontOption(nil), opts...)
		cfg.fontSourceFS = nil
		cfg.fontSourceCfg = nil
	}
}

// WithFontSourceConfig loads a complete math/text/fallback font set from fsys.
func WithFontSourceConfig(fsys fs.FS, config fontsource.Config) EngineOption {
	return func(cfg *engineConfig) {
		cfg.fonts = nil
		cfg.fontBytes = nil
		cfg.fontFS = nil
		cfg.fontSourceFS = fsys
		cp := config
		cfg.fontSourceCfg = &cp
	}
}

// WithDefaultDialect sets the Engine's default input dialect (TeX or Typst).
func WithDefaultDialect(d Dialect) EngineOption {
	return func(cfg *engineConfig) {
		cfg.dialect = d
	}
}

// WithCacheCapacity sets the bounded LRU compiled-formula cache size.
// Zero or negative values disable caching; default is DefaultCacheCapacity (256).
func WithCacheCapacity(n int) EngineOption {
	return func(cfg *engineConfig) {
		cfg.cacheCapacity = n
		cfg.cacheSet = true
	}
}

// WithLimits configures Untie resource limits for parsing and layout.
func WithLimits(limits untie.Limits) EngineOption {
	return func(cfg *engineConfig) {
		cfg.limits = limits
	}
}

// WithParseOptions configures default TeX macros, references, and parse limits.
func WithParseOptions(opts untie.ParseOptions) EngineOption {
	return func(cfg *engineConfig) {
		cfg.parseOptions = cloneParseOptions(opts)
	}
}

// WithRecovery sets Untie's layout recovery mode (default: untie.RecoveryVisible).
func WithRecovery(mode untie.RecoveryMode) EngineOption {
	return func(cfg *engineConfig) {
		cfg.recovery = mode
		cfg.recoverySet = true
	}
}

// Engine is a concurrency-safe Untie renderer paired with a bounded LRU cache
// of pre-compiled Etch vector drawing lists.
type Engine struct {
	renderer *untie.Renderer
	dialect  Dialect
	parse    untie.ParseOptions
	cache    *compiledCache
}

var (
	defaultEngineOnce sync.Once
	defaultEngine     *Engine
	defaultEngineErr  error
)

// DefaultEngine returns a shared concurrency-safe Engine backed by the embedded
// STIX Two Math font and DefaultCacheCapacity.
func DefaultEngine() (*Engine, error) {
	defaultEngineOnce.Do(func() {
		defaultEngine, defaultEngineErr = NewEngine()
	})
	return defaultEngine, defaultEngineErr
}

// NewEngine prepares a new concurrency-safe Engine. With no font options, it
// uses DefaultFontSet() (the embedded STIX Two Math OpenType font).
func NewEngine(opts ...EngineOption) (*Engine, error) {
	cfg := engineConfig{
		dialect:       TeX,
		cacheCapacity: DefaultCacheCapacity,
		recovery:      untie.RecoveryVisible,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if !cfg.cacheSet {
		cfg.cacheCapacity = DefaultCacheCapacity
	}
	if !cfg.recoverySet {
		cfg.recovery = untie.RecoveryVisible
	}

	fonts, err := resolveEngineFonts(cfg)
	if err != nil {
		return nil, err
	}

	parseCache := 128
	if cfg.cacheCapacity <= 0 {
		parseCache = 0
	} else if cfg.cacheCapacity < parseCache {
		parseCache = cfg.cacheCapacity
	}

	renderer, err := untie.NewRenderer(fonts, untie.RendererOptions{
		Limits:         cfg.limits,
		DefaultDialect: cfg.dialect,
		DefaultStyle:   untie.Style{Size: DefaultInlineFontSize},
		CacheEntries:   parseCache,
		Recovery:       cfg.recovery,
	})
	if err != nil {
		return nil, fmt.Errorf("math: untie renderer: %w", err)
	}

	return &Engine{
		renderer: renderer,
		dialect:  cfg.dialect,
		parse:    cloneParseOptions(cfg.parseOptions),
		cache:    newCompiledCache(cfg.cacheCapacity),
	}, nil
}

func resolveEngineFonts(cfg engineConfig) (*untie.FontSet, error) {
	switch {
	case cfg.fonts != nil:
		return cfg.fonts, nil
	case len(cfg.fontBytes) > 0:
		return untie.LoadMathFont(cfg.fontBytes, cfg.fontOpts...)
	case cfg.fontFS != nil:
		return fontsource.LoadMath(cfg.fontFS, cfg.fontPath, cfg.fontFSOpts...)
	case cfg.fontSourceFS != nil && cfg.fontSourceCfg != nil:
		return fontsource.LoadSet(cfg.fontSourceFS, *cfg.fontSourceCfg)
	default:
		return DefaultFontSet()
	}
}

// Compile parses, lays out, and pre-compiles tex for Etch Canvas drawing.
// Results are cached in the Engine's bounded LRU cache. Compile never panics
// and always returns a non-nil *Compiled (recording any fatal error in HasErrors
// and ErrorText).
func (e *Engine) Compile(tex string, mode Mode, style LayoutStyle) *Compiled {
	compiled, _ := e.CompileContext(context.Background(), tex, mode, style)
	return compiled
}

// CompileContext is Compile with cooperative context cancellation.
func (e *Engine) CompileContext(ctx context.Context, tex string, mode Mode, style LayoutStyle) (out *Compiled, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("math: compile panic: %v", r)
			out = fallbackCompiled(tex, mode, normalizeFontSize(mode, style.FontSize), nil, err)
		}
	}()

	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return fallbackCompiled(tex, mode, normalizeFontSize(mode, style.FontSize), nil, err), err
	}
	if e == nil || e.renderer == nil {
		engErr := errors.New("math: engine unavailable")
		return fallbackCompiled(tex, mode, normalizeFontSize(mode, style.FontSize), nil, engErr), engErr
	}

	if mode != ModeInline && mode != ModeDisplay {
		mode = ModeInline
	}
	dialect := style.Dialect
	if dialect == 0 {
		dialect = e.dialect
	}
	fontSize := normalizeFontSize(mode, style.FontSize)

	key := makeCacheKey(tex, dialect, mode, style, fontSize)
	if cached, ok := e.cache.get(key); ok {
		return cached, nil
	}

	untieStyle := untie.Style{
		Size:        fontSize,
		GenerateAlt: style.GenerateAlt,
		ColorPolicy: style.ColorPolicy,
		PixelGrid:   style.PixelGrid,
	}
	if mode == ModeDisplay && isPositiveFinite(style.MaxWidth) {
		untieStyle.MaxWidth = style.MaxWidth
		untieStyle.Align = style.Align
	}

	res, renderErr := e.renderer.Render(ctx, tex, untie.RenderRequest{
		Dialect: dialect,
		Mode:    mode,
		Style:   untieStyle,
		Parse:   e.parse,
	})
	if renderErr != nil || res == nil || res.Box == nil {
		var diags []untie.Diagnostic
		if res != nil {
			diags = res.Diagnostics
		}
		if renderErr == nil {
			renderErr = errors.New("math: untie returned empty box")
		}
		// Never cache context cancellations; do cache deterministic fatal failures.
		compiled := fallbackCompiled(tex, mode, fontSize, diags, renderErr)
		if !errors.Is(renderErr, context.Canceled) && !errors.Is(renderErr, context.DeadlineExceeded) {
			e.cache.put(key, compiled)
		}
		return compiled, renderErr
	}

	compiled := buildCompiled(tex, dialect, mode, fontSize, res, style.IncludeOverflow)
	e.cache.put(key, compiled)
	return compiled, nil
}

// Measure returns baseline-relative formula dimensions in DIPs using the
// Engine's LRU cache.
func (e *Engine) Measure(tex string, mode Mode, style LayoutStyle) Metrics {
	return e.Compile(tex, mode, style).Metrics()
}

// CacheStats returns the Engine's LRU cache metrics.
func (e *Engine) CacheStats() CacheStats {
	if e == nil {
		return CacheStats{}
	}
	return e.cache.stats()
}

// ClearCache evicts all entries from the Engine's compiled formula cache.
func (e *Engine) ClearCache() {
	if e != nil && e.cache != nil {
		e.cache.clear()
	}
}

// Compile compiles tex using DefaultEngine().
func Compile(tex string, mode Mode, style LayoutStyle) *Compiled {
	eng, err := DefaultEngine()
	if err != nil {
		return fallbackCompiled(tex, mode, normalizeFontSize(mode, style.FontSize), nil, err)
	}
	return eng.Compile(tex, mode, style)
}

// Measure measures tex using DefaultEngine().
func Measure(tex string, mode Mode, style LayoutStyle) Metrics {
	return Compile(tex, mode, style).Metrics()
}

type pathScaleKey struct {
	index  int
	emBits uint32
}

func buildCompiled(
	source string,
	dialect Dialect,
	mode Mode,
	fontSize float32,
	res *untie.RenderResult,
	includeOverflow bool,
) *Compiled {
	box := res.Box
	bounds := box.Bounds()
	metrics := computeMetrics(box, bounds, includeOverflow)

	// Pre-compile unique (PathIndex, Em) templates into immutable svg.Path values
	// at actual DIP scale so CurveTable hashes deduplicate identical glyphs and
	// Draw performs zero path allocations.
	builtPaths := make(map[pathScaleKey]svg.Path, len(box.Paths))
	items := make([]compiledItem, 0, len(box.Items))

	_ = render.Walk(box, func(cmd render.Command) error {
		switch cmd.Kind {
		case render.CommandRule:
			if cmd.Rect.Width <= 0 || cmd.Rect.Height <= 0 {
				return nil
			}
			items = append(items, compiledItem{
				isRule: true,
				paint:  cmd.Paint,
				rect: geom.RectF{
					X: float64(cmd.Rect.X),
					Y: float64(cmd.Rect.Y),
					W: float64(cmd.Rect.Width),
					H: float64(cmd.Rect.Height),
				},
			})
		case render.CommandPath:
			if len(cmd.Path.Segments) == 0 || !isPositiveFinite(cmd.Em) {
				return nil
			}
			// Find template index? Walk provides the PathTemplate directly; deduplicate
			// using slice backing pointer + length + Em so repeated glyphs share one svg.Path.
			pk := pathScaleKey{
				index:  pathTemplateKey(box, cmd),
				emBits: math.Float32bits(cmd.Em),
			}
			p, ok := builtPaths[pk]
			if !ok {
				p = buildScaledGlyphPath(cmd.Path, cmd.Em)
				if pk.index >= 0 {
					builtPaths[pk] = p
				}
			}
			if p.Empty() {
				return nil
			}
			items = append(items, compiledItem{
				isRule: false,
				paint:  cmd.Paint,
				path:   p,
				atX:    cmd.At.X,
				atY:    cmd.At.Y,
			})
		}
		return nil
	})

	hasErr, errText := summarizeDiagnostics(res.Diagnostics, nil)
	return &Compiled{
		source:      source,
		dialect:     dialect,
		mode:        mode,
		fontSize:    fontSize,
		box:         box,
		metrics:     metrics,
		bounds:      geom.RectF{X: float64(bounds.X), Y: float64(bounds.Y), W: float64(bounds.Width), H: float64(bounds.Height)},
		items:       items,
		diagnostics: cloneDiagnostics(res.Diagnostics),
		alt:         res.Alt.Clone(),
		hasErrors:   hasErr,
		errorText:   errText,
	}
}

func pathTemplateKey(box *untie.Box, cmd render.Command) int {
	if box == nil || len(cmd.Path.Segments) == 0 {
		return -1
	}
	target := &cmd.Path.Segments[0]
	for i := range box.Paths {
		if len(box.Paths[i].Segments) == len(cmd.Path.Segments) && &box.Paths[i].Segments[0] == target {
			return i
		}
	}
	return -1
}

func buildScaledGlyphPath(tmpl untie.PathTemplate, em float32) svg.Path {
	var pb svg.PathBuilder
	for _, seg := range tmpl.Segments {
		switch seg.Op {
		case untie.SegMoveTo:
			pb.MoveTo(seg.Points[0].X*em, seg.Points[0].Y*em)
		case untie.SegLineTo:
			pb.LineTo(seg.Points[0].X*em, seg.Points[0].Y*em)
		case untie.SegQuadTo:
			pb.QuadTo(
				seg.Points[0].X*em, seg.Points[0].Y*em,
				seg.Points[1].X*em, seg.Points[1].Y*em,
			)
		case untie.SegCubeTo:
			pb.CubicTo(
				seg.Points[0].X*em, seg.Points[0].Y*em,
				seg.Points[1].X*em, seg.Points[1].Y*em,
				seg.Points[2].X*em, seg.Points[2].Y*em,
			)
		case untie.SegClose:
			pb.Close()
		}
	}
	return pb.Build()
}

func computeMetrics(box *untie.Box, bounds untie.Rect, includeOverflow bool) Metrics {
	if box == nil {
		return Metrics{}
	}
	var w, asc, desc float32
	if includeOverflow {
		w = max(0, bounds.Width)
		asc = max(0, -bounds.Y)
		desc = max(0, bounds.Y+bounds.Height)
	} else {
		w = max(0, box.Width)
		asc = max(0, box.Ascent)
		desc = max(0, box.Descent)
	}
	return Metrics{
		Width:      w,
		Ascent:     asc,
		Descent:    desc,
		Height:     asc + desc,
		AxisHeight: box.AxisHeight,
		Overflow:   max(0, box.Overflow),
		Italic:     box.Italic,
	}
}

func fallbackCompiled(source string, mode Mode, fontSize float32, diags []untie.Diagnostic, err error) *Compiled {
	asc := fontSize * 0.8
	desc := fontSize * 0.25
	estW := max(fontSize, float32(len([]rune(source)))*fontSize*0.55)
	_, errText := summarizeDiagnostics(diags, err)
	return &Compiled{
		source:   source,
		mode:     mode,
		fontSize: fontSize,
		metrics: Metrics{
			Width:   estW,
			Ascent:  asc,
			Descent: desc,
			Height:  asc + desc,
		},
		bounds:      geom.RectF{X: 0, Y: float64(-asc), W: float64(estW), H: float64(asc + desc)},
		diagnostics: cloneDiagnostics(diags),
		hasErrors:   true,
		errorText:   errText,
		fatalErr:    err,
	}
}

func summarizeDiagnostics(diags []untie.Diagnostic, fatal error) (bool, string) {
	var msgs []string
	hasErr := fatal != nil
	for _, d := range diags {
		if d.Severity == untie.SeverityError {
			hasErr = true
			if msg := strings.TrimSpace(d.Message); msg != "" {
				msgs = append(msgs, msg)
			}
		}
	}
	if len(msgs) == 0 && fatal != nil {
		msgs = append(msgs, fatal.Error())
	}
	if len(msgs) == 0 {
		return hasErr, ""
	}
	if len(msgs) > 3 {
		extra := len(msgs) - 3
		msgs = append(msgs[:3], fmt.Sprintf("(+%d more)", extra))
	}
	return hasErr, strings.Join(msgs, "; ")
}

func cloneDiagnostics(in []untie.Diagnostic) []untie.Diagnostic {
	if len(in) == 0 {
		return nil
	}
	out := make([]untie.Diagnostic, len(in))
	for i, d := range in {
		out[i] = d.Clone()
	}
	return out
}

func cloneParseOptions(opts untie.ParseOptions) untie.ParseOptions {
	if len(opts.Macros) > 0 {
		m := make(map[string]untie.Macro, len(opts.Macros))
		for k, v := range opts.Macros {
			m[k] = v
		}
		opts.Macros = m
	} else {
		opts.Macros = nil
	}
	if len(opts.References) > 0 {
		r := make(map[string]string, len(opts.References))
		for k, v := range opts.References {
			r[k] = v
		}
		opts.References = r
	} else {
		opts.References = nil
	}
	return opts
}

func normalizeFontSize(mode Mode, size float32) float32 {
	if isPositiveFinite(size) {
		return size
	}
	if mode == ModeDisplay {
		return DefaultDisplayFontSize
	}
	return DefaultInlineFontSize
}

func isPositiveFinite(v float32) bool {
	f := float64(v)
	return !math.IsNaN(f) && !math.IsInf(f, 0) && v > 0
}

func colorToUntieRGBA(c ui.Color) untie.RGBA {
	r, g, b, a := c.RGBA()
	clampByte := func(v float32) uint8 {
		if v <= 0 {
			return 0
		}
		if v >= 1 {
			return 255
		}
		return uint8(math.Round(float64(v) * 255))
	}
	return untie.RGBA{
		R: clampByte(r),
		G: clampByte(g),
		B: clampByte(b),
		A: clampByte(a),
	}
}
