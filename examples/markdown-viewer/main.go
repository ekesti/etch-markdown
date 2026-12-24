package main

import (
	"fmt"
	"log"

	"ekesti.dev/etch"
	"ekesti.dev/etch-markdown/parser"
	"ekesti.dev/etch-markdown/view"
	"ekesti.dev/etch/sys/input"
	"ekesti.dev/etch/ui"
	limntheme "ekesti.dev/limn/theme"
)

const showcaseDoc = `---
title: Etch Markdown Viewer
engine: Etch + Limn + Untie
status: production
---

# Etch Markdown Viewer

Welcome to **` + "`ekesti.dev/etch-markdown`" + `** — a pure-Go, GPU-accelerated Markdown renderer for [Etch](https://ekesti.dev/etch). It combines CommonMark + GFM parsing, **Limn** syntax highlighting across 184 languages, and **Untie** TeX math typesetting with baseline-aligned inline formulas like $e^{i\pi} + 1 = 0$ and $\nabla \cdot \mathbf{E} = \frac{\rho}{\varepsilon_0}$[^1].

> [!NOTE]
> Use the sidebar Table of Contents to jump smoothly to any heading anchor, or toggle the theme in the top bar.

> [!TIP]
> Code blocks are syntax-highlighted with ` + "`ekesti.dev/limn`" + ` and support one-click clipboard copy.

## Display Mathematics

The Gaussian integral and quadratic formula rendered directly via Untie vector outlines:

$$
\int_{-\infty}^{\infty} e^{-x^2}\,dx = \sqrt{\pi} \tag{1}
$$

$$
x = \frac{-b \pm \sqrt{b^2 - 4ac}}{2a} \tag{2}
$$

## Syntax-Highlighted Code

` + "```go" + `
package main

import (
	"ekesti.dev/etch-markdown/view"
	"ekesti.dev/etch/ui"
)

func RenderDoc(c *ui.Ctx, src string, ctrl *view.Controller) ui.Node {
	return view.Markdown(c, src, view.Options{
		Controller:      ctrl,
		MaxContentWidth: 820,
	})
}
` + "```" + `

## Architecture Summary

| Package | Responsibility | External Dependencies |
| :--- | :--- | ---: |
| ` + "`ast`" + ` | Immutable AST, spans, slugs, structural hashes | stdlib |
| ` + "`parser`" + ` | CommonMark, GFM, TeX math, callouts, streaming | ` + "`ast`" + ` |
| ` + "`math`" + ` | Untie TeX/Typst engine, STIX Two Math font, cache | Untie + Etch |
| ` + "`view`" + ` | Headless Markdown view, Limn code blocks, TOC | Limn + Etch |

## Interactive Checklist

- [x] Full CommonMark & GitHub Flavored Markdown
- [x] Untie display & baseline-aligned inline math
- [ ] Click checkboxes to test interactive task callbacks
- [ ] Jump between sections using the TOC sidebar

> [!WARNING]
> Currency literals such as $19.99 and $49.00 are automatically preserved as text without false math triggers.

[^1]: Footnote references jump directly to this section, and the backlink arrow returns to the top of the document.
`

func main() {
	etch.App.SetName("Etch Markdown Viewer")

	doc := parser.Parse(showcaseDoc)
	toc := doc.TOC()

	var ctrl view.Controller
	darkMode := ui.NewState(true)
	statusText := ui.NewState("Ready — click any heading, link, checkbox, or copy button")

	rootView := ui.New(func(c *ui.Ctx) {
		isDark := darkMode.Get(c)
		th := view.DefaultLightTheme()
		if isDark {
			if lt, ok := limntheme.ByName("tokyo-night"); ok {
				th = view.ThemeFromLimn(lt)
			} else {
				th = view.DefaultDarkTheme()
			}
		}

		sidebarBg := th.Surface
		ui.Col(c).Fill().Bg(th.Background).Body(func() {
			// Top toolbar.
			ui.Row(c).W(ui.Fill).PadXY(16, 10).Bg(sidebarBg).Cross(ui.AlignCenter).Gap(12).Body(func() {
				ui.Text(c, "Etch Markdown Viewer").FontSize(14).Weight(700).Fg(th.Heading)
				ui.Spacer(c)
				ui.Scope(c, func(sc *ui.Ctx) {
					ui.Text(sc, statusText.Get(sc)).FontSize(12).Fg(th.Muted)
				})
				themeLabel := "Light Theme"
				if !isDark {
					themeLabel = "Dark Theme"
				}
				ui.Box(c).PadXY(10, 5).Radius(6).Bg(th.CodeHeaderBg).
					Border(ui.Border{Width: 1, Color: th.Border}).
					Cursor(input.CursorPointer).
					OnClick(func(*ui.InputEvent) {
						darkMode.Set(!isDark)
					}).
					Body(func() {
						ui.Text(c, themeLabel).FontSize(12).Weight(600).Fg(th.Foreground)
					})
			})
			ui.Box(c).W(ui.Fill).H(ui.Px(1)).Bg(th.Border)

			// Main split: TOC sidebar + Markdown viewer.
			ui.Row(c).Fill().Body(func() {
				ui.Col(c).W(ui.Px(220)).H(ui.Fill).PadXY(12, 16).Gap(6).Bg(sidebarBg).Body(func() {
					ui.Text(c, "CONTENTS").FontSize(11).Weight(700).Fg(th.Muted)
					for i, entry := range toc {
						e := entry
						indent := float32(max(e.Level-1, 0) * 10)
						ui.Key(c, i, func() {
							ui.Box(c).W(ui.Fill).PadTRBL(4, 8, 4, 8+indent).Radius(5).
								Cursor(input.CursorPointer).
								OnClick(func(*ui.InputEvent) {
									if ctrl.ScrollToSlug(e.Slug) {
										statusText.Set("Jumped to #" + e.Slug)
									}
								}).
								Body(func() {
									ui.Text(c, e.Title).FontSize(12.5).Fg(th.Foreground)
								})
						})
					}
				})
				ui.Box(c).W(ui.Px(1)).H(ui.Fill).Bg(th.Border)

				view.Document(c, doc, view.Options{
					Theme:           th,
					Controller:      &ctrl,
					MaxContentWidth: 820,
					OnLinkClick: func(href, _ string) {
						statusText.Set("Link clicked: " + href)
					},
					OnCheckboxToggle: func(idx int, checked bool) {
						statusText.Set(fmt.Sprintf("Task #%d toggled -> %v", idx+1, checked))
					},
					OnCopyCode: func(lang, _ string) {
						statusText.Set("Copied " + lang + " code block to clipboard")
					},
					OnHeadingClick: func(slug string) {
						statusText.Set("Heading anchor: #" + slug)
					},
				}).Fill()
			})
		})
	})

	etch.App.WhenReady(func() {
		if _, err := etch.NewWindow(etch.WindowOptions{
			Title:           "Etch Markdown Viewer",
			Width:           1100,
			Height:          760,
			BackgroundColor: "light-dark(#ffffff, #14171d)",
			Content:         rootView.Content(),
		}); err != nil {
			log.Fatal(err)
		}
	})
	log.Fatal(etch.App.Run())
}
