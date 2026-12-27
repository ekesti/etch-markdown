package view_test

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ekesti.dev/etch-markdown/ast"
	"ekesti.dev/etch-markdown/parser"
	"ekesti.dev/etch-markdown/view"
	"ekesti.dev/etch/sys/input"
	"ekesti.dev/etch/ui"
	"ekesti.dev/etch/ui/uitest"
	"ekesti.dev/limn"
	limntheme "ekesti.dev/limn/theme"
)

const kitchenSinkMarkdown = `---
title: Etch Markdown Engine
author: Ekesti Team
version: 1.0
---

# Etch Markdown Showcase

Render rich **bold**, *italic*, ***bold italic***, ~~strikethrough~~, ==highlighted==, ` + "`inline code`" + `, clickable [Etch Docs](https://ekesti.dev/etch "Etch Documentation"), and flowing inline TeX math like $E = mc^2$ and $\sum_{i=1}^{n} i = \frac{n(n+1)}{2}$ seamlessly aligned to the text baseline[^1].

> [!TIP]
> Per-block memoization keeps completed sections untouched while streaming live tokens or scrolling at 120 Hz.

> [!WARNING]
> Currency amounts like $5 and $10 stay plain text rather than triggering inline math.

## Display Mathematics

$$
\int_{-\infty}^{\infty} e^{-x^2}\,dx = \sqrt{\pi} \quad\text{and}\quad x = \frac{-b \pm \sqrt{b^2 - 4ac}}{2a} \tag{1}
$$

## Syntax-Highlighted Code

` + "```go" + `
package main

import (
	"fmt"
	"ekesti.dev/etch-markdown/view"
)

func main() {
	fmt.Println(view.Slug("Hello, Etch Markdown!"))
}
` + "```" + `

## Comparison Table

| Layer | Dependency | Highlight | Latency |
| :--- | :---: | :---: | ---: |
| ` + "`ast`" + ` | stdlib | Immutable AST | 0 ns |
| ` + "`parser`" + ` | ` + "`ast`" + ` | Streaming | 240 µs |
| ` + "`math`" + ` | Untie | STIX Two Math | 49 ns |
| ` + "`view`" + ` | Etch + Limn | GPU Canvas | <1 ms |

## Interactive Task List

- [x] CommonMark + GFM tables & autolinks
- [ ] Click this checkbox to toggle task state
- [x] Nested list support
  - Second-level bullet with **emphasis** and ` + "`code`" + `
  - Third item with $\alpha + \beta = \gamma$

> "Simplicity is prerequisite for reliability." — Edsger W. Dijkstra

Term
: Definition list entry rendered with clean semantic indentation.

---

[^1]: Footnotes automatically gather at the end of the document with clickable jump links and backlinks.
`

func TestKitchenSinkRenderDarkAndLightAndNoDevWarnings(t *testing.T) {
	t.Parallel()

	var ctrl view.Controller
	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Box(c).Fill().Body(func() {
			view.Markdown(c, kitchenSinkMarkdown, view.Options{
				Controller:      &ctrl,
				MaxContentWidth: 820,
				TestID:          "md-kitchen-sink",
			}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   960,
		Height:  1180,
		Scale:   2,
		Backend: uitest.BackendSoftware,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	// Light mode render + screenshot.
	tv.SetDark(false)
	tv.StepFrame(16 * time.Millisecond)
	tv.AssertNoDevWarnings(t)

	lightShot := tv.Screenshot()
	if lightShot == nil {
		t.Fatal("light Screenshot returned nil")
	}

	// Dark mode render + screenshot.
	tv.SetDark(true)
	tv.StepFrame(16 * time.Millisecond)
	tv.AssertNoDevWarnings(t)

	darkShot := tv.Screenshot()
	if darkShot == nil {
		t.Fatal("dark Screenshot returned nil")
	}

	// Verify dark and light renders are visually distinct.
	diffCount, _, _, _ := uitest.CompareGolden(darkShot, lightShot, uitest.GoldenOptions{ChannelTolerance: 4})
	if diffCount < 10000 {
		t.Fatalf("expected substantial pixel difference between dark and light themes, got %d differing pixels", diffCount)
	}

	// Verify TOC headings populated via Controller.
	headings := ctrl.Headings()
	if len(headings) < 4 {
		t.Fatalf("expected >= 4 headings in TOC, got %d", len(headings))
	}
	if headings[0].Slug != "etch-markdown-showcase" {
		t.Fatalf("headings[0].Slug = %q, want %q", headings[0].Slug, "etch-markdown-showcase")
	}

	if dir := os.Getenv("ETCH_MD_SCREENSHOT_DIR"); dir != "" {
		saveTestPNG(t, filepath.Join(dir, "markdown-showcase-dark.png"), darkShot)
		saveTestPNG(t, filepath.Join(dir, "markdown-showcase-light.png"), lightShot)
	}
}

func TestScrollZeroParentRebuildsAndScrollToSlug(t *testing.T) {
	t.Parallel()

	var sb strings.Builder
	sb.WriteString("# Top Section\n\n")
	for i := 1; i <= 24; i++ {
		fmt.Fprintf(&sb, "## Section %d\n\nParagraph %d with **rich text**, `code`, and inline math $x_%d^2 + y_%d^2 = r^2$.\n\n", i, i, i, i)
	}
	sb.WriteString("## Target Anchor\n\nReached the bottom target section.\n")
	src := sb.String()

	var ctrl view.Controller
	var scroll ui.ScrollState
	parentBuilds := 0

	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		parentBuilds++
		ui.Box(c).Fill().Body(func() {
			view.Markdown(c, src, view.Options{
				Controller: &ctrl,
				Scroll:     &scroll,
				TestID:     "md-scroll",
			}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   720,
		Height:  420,
		Backend: uitest.BackendNoop,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	tv.StepFrame(16 * time.Millisecond)
	buildsInitial := parentBuilds

	// Scroll via Controller.SetScrollY and wheel gestures — MUST cause 0 parent L2 rebuilds!
	ctrl.SetScrollY(300)
	tv.StepFrame(16 * time.Millisecond)
	if got := ctrl.ScrollY(); got < 250 {
		t.Fatalf("ScrollY after SetScrollY(300) = %.1f, want >= 250", got)
	}
	for range 8 {
		tv.Scroll(320, 200, 0, -40)
	}
	tv.StepFrame(16 * time.Millisecond)

	// ScrollToSlug jumps straight to target heading.
	if !ctrl.ScrollToSlug("target-anchor") {
		t.Fatal("ScrollToSlug(\"target-anchor\") returned false")
	}
	tv.StepFrame(16 * time.Millisecond)
	if ctrl.ScrollY() <= 400 {
		t.Fatalf("ScrollY after ScrollToSlug(\"target-anchor\") = %.1f, expected > 400", ctrl.ScrollY())
	}
	if ctrl.ScrollToSlug("does-not-exist") {
		t.Fatal("ScrollToSlug(\"does-not-exist\") unexpectedly returned true")
	}

	if parentBuilds != buildsInitial {
		t.Fatalf("scrolling & ScrollToSlug triggered %d unexpected parent L2 rebuilds (before=%d, after=%d)",
			parentBuilds-buildsInitial, buildsInitial, parentBuilds)
	}
	tv.AssertNoDevWarnings(t)
}

func TestStreamingZeroRebuildsOfCompletedBlocks(t *testing.T) {
	t.Parallel()

	sp := parser.NewStreamParser()
	docState := ui.NewState(sp.Write("# Streamed Heading\n\nCompleted intro paragraph.\n\n"))

	var headingBuilds atomic.Int32
	var codeBuilds atomic.Int32

	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		doc := docState.Get(c)
		ui.Box(c).Fill().Body(func() {
			view.Document(c, doc, view.Options{
				Streaming: true,
				TestID:    "md-stream",
				RenderHeading: func(c *ui.Ctx, p *view.HeadingParts) {
					headingBuilds.Add(1)
					p.Body(c)
				},
				CodeBlockView: func(c *ui.Ctx, p *view.CodeBlockParts) {
					codeBuilds.Add(1)
					p.Body(c)
				},
			}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   760,
		Height:  520,
		Backend: uitest.BackendNoop,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	tv.StepFrame(16 * time.Millisecond)
	if headingBuilds.Load() != 1 {
		t.Fatalf("initial heading builds = %d, want 1", headingBuilds.Load())
	}

	// Stream a completed code block, then stream 12 incremental chunks of a trailing paragraph.
	docState.Set(sp.Write("```go\nfunc add(a, b int) int { return a + b }\n```\n\n"))
	tv.StepFrame(16 * time.Millisecond)

	// Commit code block by starting a following paragraph.
	docState.Set(sp.Write("Streaming answer: "))
	tv.StepFrame(16 * time.Millisecond)

	headingAfterCode := headingBuilds.Load()
	codeAfterStable := codeBuilds.Load()
	if codeAfterStable == 0 {
		t.Fatal("expected code block to build at least once")
	}

	chunks := []string{
		"The ", "Euler ", "identity ", "$e^{i\\pi} + 1 = 0$", " ",
		"connects ", "five ", "fundamental ", "constants ", "in ", "mathematics.", "\n",
	}
	for _, ch := range chunks {
		docState.Set(sp.Write(ch))
		tv.StepFrame(16 * time.Millisecond)
	}
	docState.Set(sp.Finish())
	tv.StepFrame(16 * time.Millisecond)

	if got := headingBuilds.Load(); got != headingAfterCode {
		t.Fatalf("completed heading rebuilt %d times during streaming (before=%d, after=%d)",
			got-headingAfterCode, headingAfterCode, got)
	}
	if got := codeBuilds.Load(); got != codeAfterStable {
		t.Fatalf("completed code block rebuilt %d times during streaming (before=%d, after=%d)",
			got-codeAfterStable, codeAfterStable, got)
	}
	tv.AssertNoDevWarnings(t)
}

func TestInteractiveCheckboxesLinksCopyAndCustomHooks(t *testing.T) {
	t.Parallel()

	src := `# Interactive

Visit [Example](https://example.com "Example Site") now.

- [ ] First task
- [x] Second task

` + "```go\nfmt.Println(\"hi\")\n```" + `
`

	var toggledIdx = -1
	var toggledVal bool
	var clickedHref, clickedTitle string
	var copiedLang, copiedCode string
	var customCodeHookCalled bool
	var headingClicked string

	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Box(c).Fill().Body(func() {
			view.Markdown(c, src, view.Options{
				TestID: "md-interactive",
				OnCheckboxToggle: func(idx int, checked bool) {
					toggledIdx = idx
					toggledVal = checked
				},
				OnLinkClick: func(href, title string) {
					clickedHref = href
					clickedTitle = title
				},
				OnCopyCode: func(lang, code string) {
					copiedLang = lang
					copiedCode = code
				},
				OnHeadingClick: func(slug string) {
					headingClicked = slug
				},
				CodeBlockView: func(c *ui.Ctx, p *view.CodeBlockParts) {
					customCodeHookCalled = true
					ui.Col(c).W(ui.Fill).Body(func() {
						ui.Box(c).TestID("custom-copy-btn").Size(ui.Px(80), ui.Px(24)).OnClick(func(ev *ui.InputEvent) {
							p.Copy()
							ev.StopPropagation()
						}).Body(func() {
							ui.Text(c, "Copy "+p.Lang)
						})
						p.Body(c)
					})
				},
			}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   680,
		Height:  480,
		Backend: uitest.BackendSoftware,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	tv.StepFrame(16 * time.Millisecond)

	if !customCodeHookCalled {
		t.Fatal("expected custom CodeBlockView hook to run")
	}

	// Toggle first checkbox (unchecked -> checked).
	tv.ClickTestID(t, "md-task-0")
	tv.StepFrame(16 * time.Millisecond)
	if toggledIdx != 0 || !toggledVal {
		t.Fatalf("OnCheckboxToggle got (%d, %v), want (0, true)", toggledIdx, toggledVal)
	}

	// Toggle again (checked -> unchecked).
	tv.ClickTestID(t, "md-task-0")
	tv.StepFrame(16 * time.Millisecond)
	if toggledIdx != 0 || toggledVal {
		t.Fatalf("second OnCheckboxToggle got (%d, %v), want (0, false)", toggledIdx, toggledVal)
	}

	// Click custom copy button inside CodeBlockView.
	tv.ClickTestID(t, "custom-copy-btn")
	tv.StepFrame(16 * time.Millisecond)
	if copiedLang != "go" || !strings.Contains(copiedCode, `fmt.Println("hi")`) {
		t.Fatalf("OnCopyCode got (%q, %q)", copiedLang, copiedCode)
	}

	// Click heading area near top-left content.
	tv.ClickAt(48, 30)
	tv.StepFrame(16 * time.Millisecond)
	if headingClicked != "interactive" {
		t.Fatalf("OnHeadingClick got %q, want %q", headingClicked, "interactive")
	}

	// Click link text ("Example" is right after "Visit " in the first paragraph).
	// Scan horizontally across paragraph line until OnLinkClick triggers.
	for _, y := range []float64{84, 90, 96} {
		for x := float64(50); x <= 145 && clickedHref == ""; x += 6 {
			tv.ClickAt(x, y)
			tv.StepFrame(16 * time.Millisecond)
		}
		if clickedHref != "" {
			break
		}
	}
	if clickedHref != "https://example.com" || clickedTitle != "Example Site" {
		t.Fatalf("OnLinkClick got (%q, %q), want (\"https://example.com\", \"Example Site\")", clickedHref, clickedTitle)
	}
	tv.AssertNoDevWarnings(t)
}

func TestCompactHoverModeAndAccessibilityRoles(t *testing.T) {
	t.Parallel()

	hoverDoc := "```go\nfunc Marshal(v any) ([]byte, error)\n```\n\nMarshal returns the JSON encoding of `v`.\n\n### Parameters\n\n- [x] `v`: value to encode\n\n| Key | Value |\n| --- | --- |\n| Speed | Fast |\n"

	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Box(c).Fill().Body(func() {
			view.Markdown(c, hoverDoc, view.Options{
				Compact:       true,
				WrapCode:      true,
				DisableScroll: true,
				TestID:        "md-hover",
			})
		})
	}, uitest.TestRootOpts{
		Width:   420,
		Height:  360,
		Backend: uitest.BackendSoftware,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	tv.SetAccessibility(true)
	tv.StepFrame(16 * time.Millisecond)

	tree := tv.AccessTree()
	if tree == nil || len(tree.Nodes) == 0 {
		t.Fatal("expected non-empty accessibility tree")
	}

	var sawHeading, sawCheckbox, sawTable, sawColHeader bool
	for _, n := range tree.Nodes {
		if n.Role == input.RoleHeading && n.Level == 3 && n.Label == "Parameters" {
			sawHeading = true
		}
		if n.Role == input.RoleCheckBox && n.States&input.AccessChecked != 0 {
			sawCheckbox = true
		}
		if n.Role == input.RoleTable {
			sawTable = true
		}
		if n.Role == input.RoleColumnHeader {
			sawColHeader = true
		}
	}
	if !sawHeading || !sawCheckbox || !sawTable || !sawColHeader {
		t.Fatalf("missing a11y roles: heading=%v checkbox=%v table=%v colHeader=%v",
			sawHeading, sawCheckbox, sawTable, sawColHeader)
	}
	tv.AssertNoDevWarnings(t)
}

func TestResolveImageAndAllHeadlessPartHooks(t *testing.T) {
	t.Parallel()

	src := `---
tag: demo
---

# Title

![Logo](logo.png)

> [!NOTE]
> Callout body

$$a^2 + b^2 = c^2$$

Inline math $\pi$ and footnote[^fn].

| A | B |
| - | - |
| 1 | 2 |

[^fn]: Footnote text.
`

	var (
		gotFM, gotHeading, gotImg, gotCallout, gotMathBlock, gotMathInline, gotTable, gotFootnote bool
		resolvedSrc                                                                               string
	)

	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Box(c).Fill().Body(func() {
			view.Markdown(c, src, view.Options{
				BaseURL: "https://cdn.example.com/docs/",
				ResolveImage: func(u string) (view.ImageSource, bool) {
					resolvedSrc = u
					img := image.NewRGBA(image.Rect(0, 0, 16, 16))
					for y := range 16 {
						for x := range 16 {
							img.SetRGBA(x, y, color.RGBA{R: 97, G: 175, B: 239, A: 255})
						}
					}
					if res := c.Resources(); res != nil {
						if h, uerr := res.UploadImage(img); uerr == nil {
							return view.ImageSource{Image: h, Width: 32, Height: 32}, true
						}
					}
					return view.ImageSource{}, false
				},
				RenderFrontmatter: func(c *ui.Ctx, p *view.FrontmatterParts) {
					gotFM = true
					p.Default(c)
				},
				RenderHeading: func(c *ui.Ctx, p *view.HeadingParts) {
					gotHeading = true
					p.Body(c)
				},
				RenderImage: func(c *ui.Ctx, p *view.ImageParts) {
					gotImg = true
					p.Default(c)
				},
				RenderCallout: func(c *ui.Ctx, p *view.CalloutParts) {
					gotCallout = true
					p.Body(c)
				},
				RenderMathBlock: func(c *ui.Ctx, p *view.MathBlockParts) {
					gotMathBlock = true
					p.Default(c)
				},
				RenderMathInline: func(c *ui.Ctx, p *view.MathInlineParts) {
					gotMathInline = true
					p.Default(c)
				},
				RenderTable: func(c *ui.Ctx, p *view.TableParts) {
					gotTable = true
					p.Default(c)
				},
				RenderFootnote: func(c *ui.Ctx, p *view.FootnoteParts) {
					gotFootnote = true
					p.Body(c)
				},
			}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   720,
		Height:  640,
		Backend: uitest.BackendSoftware,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	tv.StepFrame(16 * time.Millisecond)

	if !gotFM || !gotHeading || !gotImg || !gotCallout || !gotMathBlock || !gotMathInline || !gotTable || !gotFootnote {
		t.Fatalf("headless hooks missing: fm=%v heading=%v img=%v callout=%v mathBlk=%v mathInl=%v table=%v fn=%v",
			gotFM, gotHeading, gotImg, gotCallout, gotMathBlock, gotMathInline, gotTable, gotFootnote)
	}
	if resolvedSrc != "https://cdn.example.com/docs/logo.png" {
		t.Fatalf("ResolveImage URL = %q, want %q", resolvedSrc, "https://cdn.example.com/docs/logo.png")
	}
	tv.AssertNoDevWarnings(t)
}

func TestThemeFromLimnAndSlug(t *testing.T) {
	t.Parallel()

	lt, ok := limntheme.ByName("tokyo-night")
	if !ok {
		t.Fatal("limn tokyo-night theme not found")
	}
	th := view.ThemeFromLimn(lt)
	if th.Background.IsZero() || th.Foreground.IsZero() || th.TokenColor(limn.Keyword).IsZero() || th.TokenColor(limn.String).IsZero() {
		t.Fatalf("ThemeFromLimn produced zero colors: bg=%+v fg=%+v kwd=%+v", th.Background, th.Foreground, th.TokenColor(limn.Keyword))
	}
	if th.CalloutColor(ast.CalloutTip).IsZero() || th.CalloutColor(ast.CalloutCaution).IsZero() {
		t.Fatal("ThemeFromLimn produced zero callout colors")
	}
	if got := view.Slug("Hello, Etch Markdown!"); got != "hello-etch-markdown" {
		t.Fatalf("view.Slug = %q, want %q", got, "hello-etch-markdown")
	}
}

func TestDynamicStyleReshapeAndRenderBlockHook(t *testing.T) {
	t.Parallel()

	src := "A paragraph that wraps across multiple lines when rendered at larger font sizes inside a constrained column width.\n\n> Custom intercepted quote\n"
	fontSize := ui.NewState(float32(22))
	compact := ui.NewState(false)
	var interceptedBlock atomic.Bool
	var scroll ui.ScrollState

	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		fs := fontSize.Get(c)
		isCompact := compact.Get(c)
		ui.Box(c).Fill().Body(func() {
			view.Markdown(c, src, view.Options{
				Scroll:  &scroll,
				Compact: isCompact,
				Theme:   view.Theme{FontSize: fs},
				RenderBlock: func(c *ui.Ctx, blk ast.Block) bool {
					if bq, ok := blk.(*ast.Blockquote); ok {
						interceptedBlock.Store(true)
						ui.Box(c).TestID("custom-bq").PadAll(6).Body(func() {
							ui.Text(c, ast.BlockPlainText(bq))
						})
						return true
					}
					return false
				},
			}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   320,
		Height:  400,
		Backend: uitest.BackendSoftware,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	tv.StepFrame(16 * time.Millisecond)
	if !interceptedBlock.Load() {
		t.Fatal("expected Options.RenderBlock to intercept Blockquote")
	}
	bqLarge := tv.MustFindByTestID(t, "custom-bq")
	largeY := bqLarge.Bounds.Y

	// Shrink font size and enable Compact on identical plainText — paragraph MUST reshape smaller!
	fontSize.Set(11)
	compact.Set(true)
	tv.StepFrame(16 * time.Millisecond)

	bqSmall := tv.MustFindByTestID(t, "custom-bq")
	if bqSmall.Bounds.Y >= largeY-20 {
		t.Fatalf("expected paragraph to reshape smaller on FontSize 22->11 + Compact=true: largeY=%.1f smallY=%.1f",
			largeY, bqSmall.Bounds.Y)
	}
	tv.AssertNoDevWarnings(t)
}

func saveTestPNG(t *testing.T, path string, img *image.NRGBA) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatalf("png encode %s: %v", path, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close %s: %v", path, err)
	}
}

func TestMarkdownTableRowsNoParentOverflow(t *testing.T) {
	t.Parallel()

	src := `# Tables

## Wide Table

| Column Alpha | Column Beta | Column Gamma | Column Delta |
| :--- | :---: | :---: | ---: |
| First value with text | Second cell entry | Third column data | 123.45 ms |
| Another row entry | Middle value here | Extra metadata | 678.90 ms |

## Narrow Table

| Key | Val |
| --- | --- |
| a | 1 |
`

	// Viewport width 360 is narrower than the 4-column table so totalTableW governs
	// inside the horizontal scroll container (exact fit for columns + dividers + 2px border).
	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Box(c).Fill().Body(func() {
			view.Markdown(c, src, view.Options{
				TestID: "md-tables",
			}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   360,
		Height:  600,
		Scale:   1,
		Backend: uitest.BackendSoftware,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	tv.StepFrame(16 * time.Millisecond)
	tv.AssertNoDevWarnings(t)

	snap := tv.Root().Dev().TreeSnapshot()
	byID := make(map[ui.NodeID]ui.DevNodeInfo, len(snap))
	for _, n := range snap {
		byID[n.ID] = n
	}

	inTableSubtree := func(id ui.NodeID) bool {
		for cur, ok := byID[id]; ok && cur.Parent != 0; cur, ok = byID[cur.Parent] {
			if p, pok := byID[cur.Parent]; pok && p.Role == input.RoleTable {
				return true
			}
		}
		return false
	}

	tables, rows, headers, cells := 0, 0, 0, 0
	for _, n := range snap {
		switch n.Role {
		case input.RoleTable:
			tables++
		case input.RoleRow:
			rows++
		case input.RoleColumnHeader:
			headers++
		case input.RoleCell:
			cells++
		}
		if !n.Visible || !inTableSubtree(n.ID) {
			continue
		}
		p, ok := byID[n.Parent]
		if !ok || p.Bounds.W <= 0 {
			continue
		}
		if n.Bounds.X < p.Bounds.X-0.5 || n.Bounds.X+n.Bounds.W > p.Bounds.X+p.Bounds.W+0.5 {
			t.Fatalf("table parent_overflow: node id=%d role=%v label=%q bounds=%+v overflows parent id=%d role=%v bounds=%+v",
				n.ID, n.Role, n.Label, n.Bounds, p.ID, p.Role, p.Bounds)
		}
	}
	if tables != 2 || rows < 5 || headers != 6 || cells < 10 {
		t.Fatalf("unexpected table structure: tables=%d rows=%d headers=%d cells=%d", tables, rows, headers, cells)
	}
}
