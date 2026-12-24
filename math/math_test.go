package math_test

import (
	"context"
	"image/png"
	stdmath "math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"ekesti.dev/etch-markdown/math"
	"ekesti.dev/etch/gfx/geom"
	"ekesti.dev/etch/gfx/text"
	"ekesti.dev/etch/sys/input"
	"ekesti.dev/etch/ui"
	"ekesti.dev/etch/ui/uitest"
	"github.com/caelyreth/untie"
)

func TestDefaultFontAndComplexTeX(t *testing.T) {
	t.Parallel()

	eng, err := math.DefaultEngine()
	if err != nil {
		t.Fatalf("DefaultEngine: %v", err)
	}

	cases := []struct {
		name    string
		dialect math.Dialect
		mode    math.Mode
		src     string
	}{
		{"quadratic", math.TeX, math.ModeDisplay, `x = \frac{-b \pm \sqrt{b^2 - 4ac}}{2a}`},
		{"gaussian-integral", math.TeX, math.ModeDisplay, `\int_{-\infty}^{\infty} e^{-x^2}\,dx = \sqrt{\pi}`},
		{"basel-sum", math.TeX, math.ModeDisplay, `\sum_{n=1}^{\infty} \frac{1}{n^2} = \frac{\pi^2}{6}`},
		{"rotation-matrix", math.TeX, math.ModeDisplay, `R(\theta) = \begin{pmatrix} \cos\theta & -\sin\theta & 0 \\ \sin\theta & \cos\theta & 0 \\ 0 & 0 & 1 \end{pmatrix}`},
		{"piecewise-cases", math.TeX, math.ModeDisplay, `|x| = \begin{cases} x & x \ge 0 \\ -x & x < 0 \end{cases}`},
		{"nested-radical-frac", math.TeX, math.ModeDisplay, `\sqrt[3]{\frac{a^2 + b^2}{1 + \frac{1}{c}}}`},
		{"accents-alphabets", math.TeX, math.ModeDisplay, `\hat{x} + \vec{v} + \overline{z} \in \mathcal{L}(\mathbb{R}^n) \otimes \mathfrak{g}`},
		{"chemistry", math.TeX, math.ModeDisplay, `\ce{2H2 + O2 -> 2H2O}`},
		{"physics-slash", math.TeX, math.ModeDisplay, `S_F(p) = \frac{i}{\slashed{p} - m + i\epsilon}`},
		{"inline-euler", math.TeX, math.ModeInline, `e^{i\pi} + 1 = 0`},
		{"typst-quadratic", math.Typst, math.ModeDisplay, `x = (-b plus.minus sqrt(b^2 - 4 a c)) / (2 a)`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			comp := eng.Compile(tc.src, tc.mode, math.LayoutStyle{
				Dialect:     tc.dialect,
				FontSize:    20,
				GenerateAlt: true,
			})
			if comp == nil {
				t.Fatalf("Compile(%q) returned nil", tc.src)
			}
			if comp.HasErrors() {
				t.Fatalf("Compile(%q) unexpected errors: %s (diags=%+v)", tc.src, comp.ErrorText(), comp.Diagnostics())
			}
			if comp.Box() == nil {
				t.Fatalf("Compile(%q) returned nil Box", tc.src)
			}
			if err := comp.Box().Validate(); err != nil {
				t.Fatalf("Compile(%q) invalid untie.Box: %v", tc.src, err)
			}
			m := comp.Metrics()
			if m.Width <= 0 || m.Height <= 0 || m.Ascent <= 0 {
				t.Fatalf("Compile(%q) degenerate metrics: %+v", tc.src, m)
			}
			alt := comp.Alt()
			if alt.Speech == "" && alt.Text == "" {
				t.Fatalf("Compile(%q) empty Alt", tc.src)
			}
		})
	}
}

func TestFontSourceAndCustomOptions(t *testing.T) {
	t.Parallel()

	memFS := fstest.MapFS{
		"math.otf": &fstest.MapFile{Data: math.DefaultFontBytes()},
	}
	engFS, err := math.NewEngine(
		math.WithFontFS(memFS, "math.otf", untie.WithFontID("mem-stix")),
		math.WithCacheCapacity(16),
		math.WithParseOptions(untie.ParseOptions{
			Macros: map[string]untie.Macro{
				"R": {Body: `\mathbb{R}`},
			},
		}),
	)
	if err != nil {
		t.Fatalf("NewEngine(WithFontFS): %v", err)
	}
	comp := engFS.Compile(`\R^3`, math.ModeInline, math.LayoutStyle{FontSize: 16})
	if comp.HasErrors() || comp.Box() == nil || comp.Metrics().Width <= 0 {
		t.Fatalf("custom macro \\R^3 failed: err=%q metrics=%+v", comp.ErrorText(), comp.Metrics())
	}

	engBytes, err := math.NewEngine(
		math.WithFontBytes(math.DefaultFontBytes(), untie.WithFontID("raw-stix")),
		math.WithDefaultDialect(math.Typst),
	)
	if err != nil {
		t.Fatalf("NewEngine(WithFontBytes): %v", err)
	}
	compTypst := engBytes.Compile(`sum_(k=1)^n k^2`, math.ModeDisplay, math.LayoutStyle{FontSize: 18})
	if compTypst.HasErrors() || compTypst.Box() == nil || compTypst.Metrics().Width <= 0 {
		t.Fatalf("Typst default dialect failed: err=%q", compTypst.ErrorText())
	}
}

func TestLRUCacheAndConcurrency(t *testing.T) {
	t.Parallel()

	eng, err := math.NewEngine(math.WithCacheCapacity(2))
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	c1 := eng.Compile(`x^2`, math.ModeInline, math.LayoutStyle{FontSize: 16})
	c1Hit := eng.Compile(`x^2`, math.ModeInline, math.LayoutStyle{FontSize: 16})
	if c1 != c1Hit {
		t.Fatal("expected exact pointer reuse on cache hit")
	}
	st := eng.CacheStats()
	if st.Hits != 1 || st.Misses != 1 || st.Entries != 1 {
		t.Fatalf("unexpected cache stats after hit: %+v", st)
	}

	// Different mode/fontSize must miss and occupy separate slot.
	c2 := eng.Compile(`x^2`, math.ModeDisplay, math.LayoutStyle{FontSize: 20})
	if c2 == c1 {
		t.Fatal("different mode/size collided in cache")
	}
	// Third distinct entry evicts oldest (c1).
	_ = eng.Compile(`y^2`, math.ModeInline, math.LayoutStyle{FontSize: 16})
	st = eng.CacheStats()
	if st.Entries != 2 || st.Evictions != 1 {
		t.Fatalf("expected capacity=2 and 1 eviction, got %+v", st)
	}

	eng.ClearCache()
	if got := eng.CacheStats().Entries; got != 0 {
		t.Fatalf("entries after ClearCache = %d, want 0", got)
	}

	// Concurrent stress test under -race.
	var wg sync.WaitGroup
	exprs := []string{`\frac{a}{b}`, `\sqrt{x+1}`, `\int_0^1 x\,dx`, `\alpha + \beta`}
	for g := range 12 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 20 {
				src := exprs[(id+i)%len(exprs)]
				c := eng.Compile(src, math.ModeInline, math.LayoutStyle{FontSize: 16})
				if c == nil || c.Box() == nil {
					t.Errorf("concurrent compile(%q) returned nil box", src)
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestInvalidTeXRecoveryAndNeverPanics(t *testing.T) {
	t.Parallel()

	eng, err := math.NewEngine(math.WithCacheCapacity(16))
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	badInputs := []struct {
		name string
		src  string
		size float32
	}{
		{"unclosed-frac", `\frac{1}{`, 18},
		{"unknown-cmd", `\totallyunknowncmd{x} + 1`, 18},
		{"unclosed-matrix", `\begin{pmatrix} 1 & 2`, 18},
		{"dangling-sup", `x^`, 18},
		{"empty", ``, 18},
		{"nan-size", `x+1`, float32(stdmath.NaN())},
		{"inf-size", `x+1`, float32(stdmath.Inf(1))},
		{"neg-size", `x+1`, -10},
	}

	for _, tc := range badInputs {
		t.Run(tc.name, func(t *testing.T) {
			comp := eng.Compile(tc.src, math.ModeDisplay, math.LayoutStyle{FontSize: tc.size, GenerateAlt: true})
			if comp == nil {
				t.Fatalf("Compile(%q) returned nil", tc.src)
			}
			if tc.name == "unclosed-frac" || tc.name == "unknown-cmd" || tc.name == "unclosed-matrix" || tc.name == "dangling-sup" {
				if !comp.HasErrors() || comp.ErrorText() == "" {
					t.Fatalf("expected error diagnostics for %q, got hasErrors=%v text=%q", tc.src, comp.HasErrors(), comp.ErrorText())
				}
			}
		})
	}

	// Nil engine and canceled context must never panic.
	var nilEng *math.Engine
	if c := nilEng.Compile(`x+1`, math.ModeInline, math.LayoutStyle{}); !c.HasErrors() {
		t.Fatal("nil Engine should produce error fallback")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if c, err := eng.CompileContext(ctx, `x+1`, math.ModeInline, math.LayoutStyle{}); err == nil || !c.HasErrors() {
		t.Fatalf("canceled context expected error, got err=%v hasErrors=%v", err, c.HasErrors())
	}

	// Render invalid TeX through math.Block and math.Inline in uitest (must never panic or warn).
	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Col(c).Fill().PadAll(12).Gap(8).Bg(ui.Hex(0xFFFFFF)).Body(func() {
			math.Block(c, `\frac{1 + \unknowncmd{x}}{`, math.WithTestID("bad-block"))
			math.Inline(c, `\sqrt{`, math.WithTestID("bad-inline"))
			// Force fatal fallback via nil-font engine isn't possible, but RecoveryStrict with
			// an impossible limit triggers fatal fallback UI path cleanly!
			strictEng, _ := math.NewEngine(
				math.WithLimits(untie.Limits{MaxNodes: 1}),
				math.WithRecovery(untie.RecoveryStrict),
			)
			math.Block(c, `\frac{1}{2} + \frac{3}{4}`, math.WithEngine(strictEng), math.WithTestID("fatal-block"))
		})
	}, uitest.TestRootOpts{Width: 480, Height: 260, Scale: 1, Backend: uitest.BackendSoftware})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	t.Cleanup(tv.Close)
	tv.StepFrame(0)
	tv.AssertNoDevWarnings(t)

	// Transition live between invalid and valid TeX to verify zero hook-shift DevWarnings.
	liveTeX := ui.NewState(`\frac{1 + \unknowncmd{x}}{`)
	tvLive, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Col(c).Fill().PadAll(12).Bg(ui.Hex(0xFFFFFF)).Body(func() {
			math.Block(c, liveTeX.Get(c), math.WithTestID("live-math"))
		})
	}, uitest.TestRootOpts{Width: 420, Height: 120, Scale: 1, Backend: uitest.BackendNoop})
	if err != nil {
		t.Fatalf("NewTestRoot live: %v", err)
	}
	t.Cleanup(tvLive.Close)
	tvLive.StepFrame(0)
	liveTeX.Set(`\frac{1 + x}{2}`)
	tvLive.StepFrame(16 * time.Millisecond)
	liveTeX.Set(`\sqrt{`)
	tvLive.StepFrame(32 * time.Millisecond)
	tvLive.AssertNoDevWarnings(t)
}

func TestBlockAndInlineRenderingDarkAndLight(t *testing.T) {
	t.Parallel()

	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		bg := ui.Hex(0xFFFFFF)
		if c.Env().Dark {
			bg = ui.Hex(0x0D1117)
		}
		ui.Col(c).Fill().PadAll(16).Gap(12).Bg(bg).Body(func() {
			math.Block(c, `x = \frac{-b \pm \sqrt{b^2 - 4ac}}{2a}`,
				math.WithFontSize(22),
				math.WithTag("(1)"),
				math.WithTestID("quad-block"),
			)
			math.Inline(c, `E = mc^2`,
				math.WithFontSize(18),
				math.WithTestID("euler-inline"),
			)
		})
	}, uitest.TestRootOpts{Width: 520, Height: 220, Scale: 1, Backend: uitest.BackendSoftware})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	t.Cleanup(tv.Close)

	tv.Harness().SetAccessibility(true)
	tv.SetDark(false)
	tv.StepFrame(0)
	tv.AssertNoDevWarnings(t)

	// Verify accessibility exposes RoleImage with Untie semantic speech label.
	atree, ok := tv.Harness().AccessTree()
	if !ok || atree == nil {
		t.Fatal("expected accessibility tree")
	}
	foundMathImg := false
	for _, n := range atree.Nodes {
		if n.Role == input.RoleImage && strings.Contains(n.Value, `\sqrt`) && n.Label != "" {
			foundMathImg = true
			break
		}
	}
	if !foundMathImg {
		t.Fatal("expected RoleImage accessibility node with semantic label for quadratic formula")
	}

	// Count dark ink pixels on white background in light mode.
	lightInk := countNonBgPixels(tv, 255, 255, 255, 40)
	if lightInk < 200 {
		t.Fatalf("light mode rendered too few ink pixels: %d", lightInk)
	}

	// Switch to dark mode and verify light ink pixels on dark background.
	tv.SetDark(true)
	tv.StepFrame(16 * time.Millisecond)
	tv.AssertNoDevWarnings(t)

	darkInk := countNonBgPixels(tv, 0x0D, 0x11, 0x17, 40)
	if darkInk < 200 {
		t.Fatalf("dark mode rendered too few ink pixels: %d", darkInk)
	}
}

func TestBlockHorizontalScrollZeroL2Rebuilds(t *testing.T) {
	t.Parallel()

	scrollState := &ui.ScrollState{}
	var builds atomic.Int32
	wideTeX := `\sum_{k=1}^{n} \frac{1}{k^2} + \frac{1}{(k+1)^2} + \frac{1}{(k+2)^2} + \frac{1}{(k+3)^2} + \frac{1}{(k+4)^2} + \frac{1}{(k+5)^2}`

	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		builds.Add(1)
		ui.Col(c).Fill().PadAll(8).Bg(ui.Hex(0xFFFFFF)).Body(func() {
			math.Block(c, wideTeX,
				math.WithFontSize(20),
				math.WithScrollState(scrollState),
				math.WithTestID("wide-math"),
			)
		})
	}, uitest.TestRootOpts{Width: 260, Height: 120, Scale: 1, Backend: uitest.BackendSoftware})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	t.Cleanup(tv.Close)

	tv.StepFrame(0)
	tv.AssertNoDevWarnings(t)
	if builds.Load() != 1 {
		t.Fatalf("initial build count = %d, want 1", builds.Load())
	}

	beforeShot := tv.Screenshot()
	// Scroll horizontally via L1 ScrollState -> must cause ZERO L2 rebuilds!
	scrollState.ScrollTo(120, 0)
	tv.StepFrame(16 * time.Millisecond)
	tv.AssertNoDevWarnings(t)

	if builds.Load() != 1 {
		t.Fatalf("horizontal scroll triggered L2 rebuild! builds = %d, want 1", builds.Load())
	}
	afterShot := tv.Screenshot()
	diffs, _, _, _ := uitest.CompareGolden(beforeShot, afterShot, uitest.GoldenOptions{ChannelTolerance: 4})
	if diffs == 0 {
		t.Fatal("expected horizontal scroll offset to shift visible math pixels")
	}

	// Dynamically toggling WithScrollable / WithScrollState must never trigger hook-count DevWarnings.
	scrollEnabled := ui.NewState(true)
	useExternal := ui.NewState(false)
	extScroll := &ui.ScrollState{}
	tvToggle, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Col(c).Fill().PadAll(8).Bg(ui.Hex(0xFFFFFF)).Body(func() {
			opts := []math.Option{
				math.WithFontSize(18),
				math.WithScrollable(scrollEnabled.Get(c)),
			}
			if useExternal.Get(c) {
				opts = append(opts, math.WithScrollState(extScroll))
			}
			math.Block(c, wideTeX, opts...)
		})
	}, uitest.TestRootOpts{Width: 260, Height: 120, Scale: 1, Backend: uitest.BackendNoop})
	if err != nil {
		t.Fatalf("NewTestRoot toggle: %v", err)
	}
	t.Cleanup(tvToggle.Close)
	tvToggle.StepFrame(0)
	scrollEnabled.Set(false)
	tvToggle.StepFrame(16 * time.Millisecond)
	scrollEnabled.Set(true)
	useExternal.Set(true)
	tvToggle.StepFrame(32 * time.Millisecond)
	useExternal.Set(false)
	tvToggle.StepFrame(48 * time.Millisecond)
	tvToggle.AssertNoDevWarnings(t)
}

func TestInlineBaselineInFlowingParagraph(t *testing.T) {
	t.Parallel()

	eng, err := math.DefaultEngine()
	if err != nil {
		t.Fatalf("DefaultEngine: %v", err)
	}

	m1 := eng.Compile(`E = mc^2`, math.ModeInline, math.LayoutStyle{FontSize: 16})
	m2 := eng.Compile(`\frac{\sqrt{\pi}}{2}`, math.ModeInline, math.LayoutStyle{FontSize: 16})
	if m1.Metrics().Width <= 0 || m2.Metrics().Width <= 0 {
		t.Fatalf("unexpected inline metrics: m1=%+v m2=%+v", m1.Metrics(), m2.Metrics())
	}

	var objDrawn int
	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Box(c).Fill().Bg(ui.Hex(0xFFFFFF)).Draw(func(cv *ui.Canvas, rect geom.RectF) {
			ts := c.TextSystem()
			if ts == nil {
				return
			}
			// Build flowing paragraph with U+FFFC inline math placeholders.
			parts := []struct {
				txt  string
				comp *math.Compiled
			}{
				{"Einstein showed ", nil},
				{"\uFFFC", m1},
				{" and the Gaussian integral yields ", nil},
				{"\uFFFC", m2},
				{" in closed form.", nil},
			}
			var sb strings.Builder
			var spans []text.Span
			objMap := make(map[int]*math.Compiled)
			runePos := 0
			for _, p := range parts {
				sb.WriteString(p.txt)
				n := len([]rune(p.txt))
				end := runePos + n
				if p.comp != nil {
					met := p.comp.Metrics()
					objMap[runePos] = p.comp
					spans = append(spans, text.Span{
						End:           end,
						ObjectWidth:   met.Width + 2,
						ObjectHeight:  met.Ascent,
						ObjectDescent: met.Descent,
					})
				} else {
					spans = append(spans, text.Span{End: end})
				}
				runePos = end
			}
			lay := ts.Layout(text.Params{
				Text:  sb.String(),
				Width: float32(rect.W) - 32,
				Style: ui.TextStyle{Size: 16, LineHeight: 1.5},
				Spans: spans,
			})
			ox, oy := float32(rect.X)+16, float32(rect.Y)+16
			cv.DrawText(ox, oy, lay, ui.Hex(0x1F2328))
			objDrawn = 0
			for li := range lay.Lines {
				line := &lay.Lines[li]
				for gi := range line.Glyphs {
					g := line.Glyphs[gi]
					if !g.Object {
						continue
					}
					if comp, ok := objMap[line.GlyphCluster(g)]; ok {
						math.DrawBaseline(cv, comp, ox+g.X+1, oy+line.Baseline, math.DrawOptions{
							Color: ui.Hex(0x1D4ED8),
						})
						objDrawn++
					}
				}
			}
		})
	}, uitest.TestRootOpts{Width: 420, Height: 120, Scale: 1, Backend: uitest.BackendSoftware})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	t.Cleanup(tv.Close)

	tv.StepFrame(0)
	tv.AssertNoDevWarnings(t)
	if objDrawn != 2 {
		t.Fatalf("expected 2 inline U+FFFC math objects drawn, got %d", objDrawn)
	}
	// Verify blue-tinted inline math ink pixels actually painted.
	bluePx := countColorPixels(tv, func(r, g, b uint8) bool {
		return int(b) > int(r)+60 && int(b) > int(g)+30
	})
	if bluePx < 80 {
		t.Fatalf("expected >= 80 blue inline math pixels, got %d", bluePx)
	}
}

func TestRenderMathGalleryScreenshot(t *testing.T) {
	t.Parallel()

	eng, err := math.DefaultEngine()
	if err != nil {
		t.Fatalf("DefaultEngine: %v", err)
	}

	renderGalleryCard := func(c *ui.Ctx, dark bool, title string) {
		bg := ui.Hex(0xFFFFFF)
		cardBg := ui.Hex(0xF8FAFC)
		border := ui.Hex(0xE2E8F0)
		fg := ui.Hex(0x0F172A)
		muted := ui.Hex(0x475569)
		accent := ui.Hex(0x2563EB)
		pal := math.DefaultLightPalette()
		if dark {
			bg = ui.Hex(0x0D1117)
			cardBg = ui.Hex(0x161B22)
			border = ui.Hex(0x30363D)
			fg = ui.Hex(0xE6EDF3)
			muted = ui.Hex(0x8B949E)
			accent = ui.Hex(0x58A6FF)
			pal = math.DefaultDarkPalette()
		}

		ui.Col(c).W(ui.Flex(1)).PadAll(20).Gap(12).Bg(bg).Radius(12).
			Border(ui.Stroke(1, border)).
			Body(func() {
				ui.Text(c, title).FontSize(15).Weight(700).Fg(fg)

				// 1. Quadratic formula + tag
				math.Block(c, `x = \frac{-b \pm \sqrt{b^2 - 4ac}}{2a}`,
					math.WithFontSize(20),
					math.WithPalette(pal),
					math.WithBg(cardBg),
					math.WithRadius(8),
					math.WithTag("(1)"),
				)

				// 2. Gaussian integral + Basel sum
				math.Block(c, `\int_{-\infty}^{\infty} e^{-x^2}\,dx = \sqrt{\pi}, \qquad \sum_{n=1}^{\infty} \frac{1}{n^2} = \frac{\pi^2}{6}`,
					math.WithFontSize(18),
					math.WithPalette(pal),
					math.WithBg(cardBg),
					math.WithRadius(8),
					math.WithTag("(2)"),
				)

				// 3. Matrix & Piecewise Cases side-by-side
				ui.Row(c).W(ui.Fill).Gap(10).Body(func() {
					ui.Box(c).W(ui.Flex(1)).Body(func() {
						math.Block(c, `R(\theta) = \begin{pmatrix} \cos\theta & -\sin\theta \\ \sin\theta & \cos\theta \end{pmatrix}`,
							math.WithFontSize(16),
							math.WithPalette(pal),
							math.WithBg(cardBg),
							math.WithRadius(8),
							math.WithPadding(8, 8),
						)
					})
					ui.Box(c).W(ui.Flex(1)).Body(func() {
						math.Block(c, `|x| = \begin{cases} x, & x \ge 0 \\ -x, & x < 0 \end{cases}`,
							math.WithFontSize(16),
							math.WithPalette(pal),
							math.WithBg(cardBg),
							math.WithRadius(8),
							math.WithPadding(8, 8),
						)
					})
				})

				// 4. Chemistry, Feynman Slash Physics, Accents & Alphabets
				math.Block(c, `\ce{2H2 + O2 -> 2H2O} \quad\big|\quad S_F(p) = \frac{i}{\slashed{p}-m} \quad\big|\quad \hat{x}, \vec{v} \in \mathcal{L}(\mathbb{R}^n)`,
					math.WithFontSize(15),
					math.WithPalette(pal),
					math.WithBg(cardBg),
					math.WithRadius(8),
					math.WithPadding(10, 8),
				)

				// 5. Flowing inline math baseline alignment via gfx/text U+FFFC
				ui.Box(c).W(ui.Fill).H(ui.Px(74)).Bg(cardBg).Radius(8).
					Draw(func(cv *ui.Canvas, rect geom.RectF) {
						ts := c.TextSystem()
						if ts == nil {
							return
						}
						in1 := eng.Compile(`E = mc^2`, math.ModeInline, math.LayoutStyle{FontSize: 14})
						in2 := eng.Compile(`\int_0^\infty e^{-x^2}\,dx = \frac{\sqrt{\pi}}{2}`, math.ModeInline, math.LayoutStyle{FontSize: 14})
						in3 := eng.Compile(`\sum_{k=1}^{n} k = \frac{n(n+1)}{2}`, math.ModeInline, math.LayoutStyle{FontSize: 14})
						segs := []struct {
							txt  string
							comp *math.Compiled
							col  ui.Color
						}{
							{"Inline baseline: by ", nil, fg},
							{"\uFFFC", in1, accent},
							{" and ", nil, fg},
							{"\uFFFC", in2, pal.Ink},
							{", we also have ", nil, fg},
							{"\uFFFC", in3, accent},
							{" aligned cleanly with prose.", nil, fg},
						}
						var sb strings.Builder
						var spans []text.Span
						objs := make(map[int]struct {
							comp *math.Compiled
							col  ui.Color
						})
						pos := 0
						for _, sg := range segs {
							sb.WriteString(sg.txt)
							end := pos + len([]rune(sg.txt))
							if sg.comp != nil {
								met := sg.comp.Metrics()
								objs[pos] = struct {
									comp *math.Compiled
									col  ui.Color
								}{sg.comp, sg.col}
								spans = append(spans, text.Span{
									End:           end,
									ObjectWidth:   met.Width + 2,
									ObjectHeight:  met.Ascent,
									ObjectDescent: met.Descent,
								})
							} else {
								spans = append(spans, text.Span{End: end})
							}
							pos = end
						}
						lay := ts.Layout(text.Params{
							Text:  sb.String(),
							Width: float32(rect.W) - 24,
							Style: ui.TextStyle{Size: 13.5, LineHeight: 1.65},
							Spans: spans,
						})
						ox, oy := float32(rect.X)+12, float32(rect.Y)+10
						cv.DrawText(ox, oy, lay, fg)
						for li := range lay.Lines {
							line := &lay.Lines[li]
							for gi := range line.Glyphs {
								g := line.Glyphs[gi]
								if !g.Object {
									continue
								}
								if o, ok := objs[line.GlyphCluster(g)]; ok {
									math.DrawBaseline(cv, o.comp, ox+g.X+1, oy+line.Baseline, math.DrawOptions{
										Palette: pal,
										Color:   o.col,
										Dark:    dark,
									})
								}
							}
						}
					})

				// 6. Graceful invalid TeX recovery
				ui.Row(c).W(ui.Fill).Gap(8).Align(ui.AlignStart, ui.AlignCenter).Body(func() {
					ui.Text(c, "Recovery:").FontSize(12).Fg(muted).NoWrap()
					ui.Box(c).W(ui.Flex(1)).Body(func() {
						math.Block(c, `\frac{a + \unknowncmd{x}}{b`,
							math.WithFontSize(15),
							math.WithPalette(pal),
							math.WithBg(cardBg),
							math.WithRadius(8),
							math.WithPadding(8, 6),
						)
					})
				})
			})
	}

	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Col(c).Fill().PadAll(18).Gap(14).Bg(ui.Hex(0x1E293B)).Body(func() {
			ui.Text(c, "ekesti.dev/etch-markdown/math — Untie v0.5.3 on Etch Canvas (2x HiDPI)").
				FontSize(17).Weight(700).Fg(ui.Hex(0xF8FAFC))
			ui.Row(c).W(ui.Fill).Gap(16).Body(func() {
				renderGalleryCard(c, true, "Dark Theme (STIX Two Math)")
				renderGalleryCard(c, false, "Light Theme (STIX Two Math)")
			})
		})
	}, uitest.TestRootOpts{Width: 1120, Height: 620, Scale: 2, Backend: uitest.BackendSoftware})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	t.Cleanup(tv.Close)

	tv.StepFrame(0)
	tv.AssertNoDevWarnings(t)

	snap := tv.Screenshot()
	if snap == nil {
		t.Fatal("empty gallery screenshot")
	}
	if outPath := os.Getenv("ETCH_MATH_GALLERY_OUT"); outPath != "" {
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", outPath, err)
		}
		f, err := os.Create(outPath)
		if err != nil {
			t.Fatalf("create %s: %v", outPath, err)
		}
		if err := png.Encode(f, snap); err != nil {
			_ = f.Close()
			t.Fatalf("png.Encode: %v", err)
		}
		if err := f.Close(); err != nil {
			t.Fatalf("close %s: %v", outPath, err)
		}
	}
}

func BenchmarkCompileCold(b *testing.B) {
	eng, err := math.NewEngine(math.WithCacheCapacity(0))
	if err != nil {
		b.Fatal(err)
	}
	const tex = `x = \frac{-b \pm \sqrt{b^2 - 4ac}}{2a}`
	style := math.LayoutStyle{FontSize: 20}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = eng.Compile(tex, math.ModeDisplay, style)
	}
}

func BenchmarkCompileCached(b *testing.B) {
	eng, err := math.NewEngine(math.WithCacheCapacity(64))
	if err != nil {
		b.Fatal(err)
	}
	const tex = `x = \frac{-b \pm \sqrt{b^2 - 4ac}}{2a}`
	style := math.LayoutStyle{FontSize: 20}
	_ = eng.Compile(tex, math.ModeDisplay, style)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = eng.Compile(tex, math.ModeDisplay, style)
	}
}

func BenchmarkCanvasDrawCached(b *testing.B) {
	eng, err := math.NewEngine(math.WithCacheCapacity(64))
	if err != nil {
		b.Fatal(err)
	}
	comp := eng.Compile(`\int_{-\infty}^{\infty} e^{-x^2}\,dx = \sqrt{\pi}`, math.ModeDisplay, math.LayoutStyle{FontSize: 20})
	drawRef := &ui.Ref{}
	drawOpts := math.DrawOptions{Palette: math.DefaultDarkPalette(), Dark: true}
	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Box(c).Ref(drawRef).Size(ui.Px(320), ui.Px(80)).Draw(func(cv *ui.Canvas, rect geom.RectF) {
			math.Draw(cv, comp, rect, drawOpts)
		})
	}, uitest.TestRootOpts{Width: 320, Height: 80, Scale: 1, Backend: uitest.BackendNoop})
	if err != nil {
		b.Fatal(err)
	}
	defer tv.Close()
	tv.StepFrame(0)

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		drawRef.RequestDraw()
		tv.StepFrame(16 * time.Millisecond)
	}
}

func countNonBgPixels(tv *uitest.TestRoot, bgR, bgG, bgB uint8, thresh int) int {
	return countColorPixels(tv, func(r, g, b uint8) bool {
		dr := int(r) - int(bgR)
		if dr < 0 {
			dr = -dr
		}
		dg := int(g) - int(bgG)
		if dg < 0 {
			dg = -dg
		}
		db := int(b) - int(bgB)
		if db < 0 {
			db = -db
		}
		return dr > thresh || dg > thresh || db > thresh
	})
}

func countColorPixels(tv *uitest.TestRoot, match func(r, g, b uint8) bool) int {
	snap := tv.Screenshot()
	if snap == nil {
		return 0
	}
	b := snap.Bounds()
	count := 0
	for y := range b.Dy() {
		row := y * snap.Stride
		for x := range b.Dx() {
			i := row + x*4
			if snap.Pix[i+3] > 0 && match(snap.Pix[i+0], snap.Pix[i+1], snap.Pix[i+2]) {
				count++
			}
		}
	}
	return count
}
