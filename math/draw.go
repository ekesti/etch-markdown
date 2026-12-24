package math

import (
	"ekesti.dev/etch/gfx/geom"
	"ekesti.dev/etch/gfx/svg"
	"ekesti.dev/etch/ui"
	"github.com/caelyreth/untie"
)

// DrawOptions controls how a Compiled formula is painted onto an Etch Canvas.
type DrawOptions struct {
	// Color overrides the foreground ink color (untie.RoleInk) when non-zero.
	// Convenient for tinting inline math to match headings, callouts, or links.
	Color ui.Color
	// Palette resolves Untie's semantic paint roles. Unset fields fall back to
	// DefaultDarkPalette (when Dark is true) or DefaultLightPalette.
	Palette Palette
	// Dark selects the default fallback palette when Palette fields are unset.
	Dark bool
	// Scale applies a uniform scale factor (<= 0 means 1.0).
	Scale float32
	// Align positions the formula horizontally inside rect in Draw (ignored by
	// DrawBaseline).
	Align Align
	// Padding reserves uniform inset inside rect in Draw.
	Padding float32
	// Fit uniformly scales the formula down to fit inside rect minus Padding
	// when wider or taller than available space. Never upscales past Scale.
	Fit bool
	// Clip restricts painting to rect in Draw.
	Clip bool
	// ShowDiagUnderline draws a subtle underline beneath diagnostic error spans.
	ShowDiagUnderline bool
}

// DrawBaseline paints compiled onto cv with its typographic baseline starting
// at (originX, baselineY) in canvas coordinates.
//
// This is the primary entry point for flowing inline math rendered inside
// gfx/text U+FFFC inline objects: pass originX = textX + glyph.X and
// baselineY = textY + line.Baseline.
func (e *Engine) DrawBaseline(cv *ui.Canvas, compiled *Compiled, originX, baselineY float32, opts DrawOptions) {
	DrawBaseline(cv, compiled, originX, baselineY, opts)
}

// Draw paints compiled inside rect according to opts (alignment, padding,
// optional fit-down scaling, and clipping).
func (e *Engine) Draw(cv *ui.Canvas, compiled *Compiled, rect geom.RectF, opts DrawOptions) {
	Draw(cv, compiled, rect, opts)
}

// DrawBaseline paints compiled onto cv with its typographic baseline starting
// at (originX, baselineY). Performs zero allocations on the hot path.
func DrawBaseline(cv *ui.Canvas, compiled *Compiled, originX, baselineY float32, opts DrawOptions) {
	if cv == nil || compiled == nil {
		return
	}
	scale := opts.Scale
	if !isPositiveFinite(scale) {
		scale = 1
	}
	pal := resolvePalette(opts.Palette, opts.Color, opts.Dark)
	drawCompiledItems(cv, compiled, originX, baselineY, scale, pal, opts.ShowDiagUnderline)
}

// Draw paints compiled inside rect according to opts.
func Draw(cv *ui.Canvas, compiled *Compiled, rect geom.RectF, opts DrawOptions) {
	if cv == nil || compiled == nil || rect.W <= 0 || rect.H <= 0 {
		return
	}
	pal := resolvePalette(opts.Palette, opts.Color, opts.Dark)

	pad := float64(max(0, opts.Padding))
	availW := max(0, rect.W-2*pad)
	availH := max(0, rect.H-2*pad)

	scale := opts.Scale
	if !isPositiveFinite(scale) {
		scale = 1
	}
	bounds := compiled.bounds
	if opts.Fit && availW > 0 && availH > 0 {
		if bounds.W > 0 {
			if sx := float32(availW / bounds.W); sx < scale {
				scale = sx
			}
		}
		if bounds.H > 0 {
			if sy := float32(availH / bounds.H); sy < scale {
				scale = sy
			}
		}
		if !isPositiveFinite(scale) {
			scale = 1
		}
	}

	s := float64(scale)
	var offsetX float64
	switch opts.Align {
	case AlignStart:
		offsetX = rect.X + pad - bounds.X*s
	case AlignEnd:
		offsetX = rect.X + rect.W - pad - (bounds.X+bounds.W)*s
	default:
		offsetX = rect.X + rect.W*0.5 - (bounds.X+bounds.W*0.5)*s
	}
	offsetY := rect.Y + rect.H*0.5 - (bounds.Y+bounds.H*0.5)*s

	if opts.Clip {
		cv.PushClip(rect)
		defer cv.PopClip()
	}
	drawCompiledItems(cv, compiled, float32(offsetX), float32(offsetY), scale, pal, opts.ShowDiagUnderline)
}

func drawCompiledItems(
	cv *ui.Canvas,
	compiled *Compiled,
	originX, baselineY, scale float32,
	pal Palette,
	showDiagUnderline bool,
) {
	if compiled.box == nil {
		// Fatal layout fallback on raw Canvas draw: paint a clean error indicator frame.
		b := compiled.bounds
		s := float64(scale)
		r := geom.RectF{
			X: float64(originX) + b.X*s,
			Y: float64(baselineY) + b.Y*s,
			W: max(4, b.W*s),
			H: max(4, b.H*s),
		}
		cv.FillRoundedRect(r, [4]float32{3, 3, 3, 3}, pal.Error.WithAlpha(0.14))
		cv.Border(r, [4]float32{3, 3, 3, 3}, 1, pal.Error.WithAlpha(0.75))
		return
	}

	if len(compiled.items) == 0 {
		return
	}

	cv.PushTranslate(originX, baselineY)
	if scale != 1 {
		cv.PushScale(scale, scale)
	}

	for i := range compiled.items {
		it := &compiled.items[i]
		col := resolvePaintColor(it.paint, pal)
		if it.isRule {
			cv.FillRect(it.rect, col)
			continue
		}
		cv.PushTranslate(it.atX, it.atY)
		cv.FillPath(it.path, svg.FillNonZero, col)
		cv.PopTransform()
	}

	if showDiagUnderline && compiled.hasErrors && compiled.box != nil {
		drawDiagnosticUnderlines(cv, compiled, pal)
	}

	if scale != 1 {
		cv.PopTransform()
	}
	cv.PopTransform()
}

func drawDiagnosticUnderlines(cv *ui.Canvas, compiled *Compiled, pal Palette) {
	box := compiled.box
	if box == nil || len(compiled.diagnostics) == 0 {
		return
	}
	thickness := max(float32(1), compiled.fontSize*0.07)
	col := pal.Error.WithAlpha(0.85)
	drewAny := false
	for _, d := range compiled.diagnostics {
		if d.Severity != untie.SeverityError || d.Range.IsDetached() || !d.Range.IsValid() {
			continue
		}
		areas := box.Covering(d.Range)
		for _, area := range areas {
			if area.Width <= 0 {
				continue
			}
			y := area.Y + area.Height + thickness*0.5
			cv.FillRect(geom.RectF{
				X: float64(area.X),
				Y: float64(y),
				W: float64(area.Width),
				H: float64(thickness),
			}, col)
			drewAny = true
		}
	}
	if !drewAny && box.Width > 0 {
		cv.FillRect(geom.RectF{
			X: 0,
			Y: float64(box.Descent + thickness*0.5),
			W: float64(box.Width),
			H: float64(thickness),
		}, col)
	}
}

func resolvePaintColor(paint untie.Paint, pal Palette) ui.Color {
	if paint.HasExplicit {
		return ui.RGBA(
			float32(paint.Explicit.R)/255,
			float32(paint.Explicit.G)/255,
			float32(paint.Explicit.B)/255,
			float32(paint.Explicit.A)/255,
		)
	}
	switch paint.Role {
	case untie.RoleError:
		return pal.Error
	case untie.RolePlaceholder:
		return pal.Placeholder
	default:
		return pal.Ink
	}
}
