package main

import (
	"log"
	"strings"
	"time"

	"ekesti.dev/etch"
	"ekesti.dev/etch-markdown/parser"
	"ekesti.dev/etch-markdown/view"
	"ekesti.dev/etch/sys/input"
	"ekesti.dev/etch/ui"
)

const sampleResponse = `# Fourier Transform Overview

The continuous **Fourier transform** decomposes a time-domain signal $f(t)$ into its constituent frequencies $\hat{f}(\xi)$:

$$
\hat{f}(\xi) = \int_{-\infty}^{\infty} f(t)\,e^{-2\pi i t \xi}\,dt \tag{1}
$$

> [!TIP]
> Completed headings, equations, and code blocks stay memoized while new tokens stream into the active tail block.

## Go Implementation Sketch

` + "```go" + `
package fft

import "math/cmplx"

func DFT(x []complex128) []complex128 {
	n := len(x)
	out := make([]complex128, n)
	for k := range n {
		var sum complex128
		for t := range n {
			angle := -2 * 3.141592653589793 * float64(k*t) / float64(n)
			sum += x[t] * cmplx.Exp(complex(0, angle))
		}
		out[k] = sum
	}
	return out
}
` + "```" + `

## Key Properties

| Property | Time Domain | Frequency Domain |
| :--- | :---: | ---: |
| Linearity | $af(t) + bg(t)$ | $a\hat{f}(\xi) + b\hat{g}(\xi)$ |
| Time Shift | $f(t - t_0)$ | $e^{-2\pi i t_0 \xi}\hat{f}(\xi)$ |
| Parseval | $\int \lvert f(t)\rvert^2 dt$ | $\int \lvert \hat{f}(\xi)\rvert^2 d\xi$ |

Streaming complete! Click **Replay** to watch incremental block stabilization again.
`

func main() {
	etch.App.SetName("Etch Streaming Markdown Chat")

	sp := parser.NewStreamParser()
	docState := ui.NewState(sp.Document())
	streaming := ui.NewState(true)
	var ctrl view.Controller

	tokens := splitStreamTokens(sampleResponse)
	replayCh := make(chan struct{}, 1)

	go func() {
		for {
			sp.Reset()
			streaming.Set(true)
			docState.Set(sp.Document())
			for _, tok := range tokens {
				docState.Set(sp.Write(tok))
				time.Sleep(24 * time.Millisecond)
			}
			docState.Set(sp.Finish())
			streaming.Set(false)
			<-replayCh
		}
	}()

	rootView := ui.New(func(c *ui.Ctx) {
		th := view.DefaultTheme(c.Env().Dark)
		ui.Col(c).Fill().Bg(th.Background).Body(func() {
			ui.Row(c).W(ui.Fill).PadXY(16, 10).Bg(th.Surface).Cross(ui.AlignCenter).Gap(10).Body(func() {
				ui.Text(c, "Streaming AI Markdown").FontSize(14).Weight(700).Fg(th.Heading)
				ui.Scope(c, func(sc *ui.Ctx) {
					if streaming.Get(sc) {
						ui.Text(sc, "● streaming…").FontSize(12).Weight(600).Fg(th.CalloutTip)
					} else {
						ui.Text(sc, "✓ complete").FontSize(12).Weight(600).Fg(th.Muted)
					}
				})
				ui.Spacer(c)
				ui.Box(c).PadXY(10, 5).Radius(6).Bg(th.CodeHeaderBg).
					Border(ui.Border{Width: 1, Color: th.Border}).
					Cursor(input.CursorPointer).
					OnClick(func(*ui.InputEvent) {
						select {
						case replayCh <- struct{}{}:
						default:
						}
					}).
					Body(func() {
						ui.Text(c, "Replay").FontSize(12).Weight(600).Fg(th.Foreground)
					})
			})
			ui.Box(c).W(ui.Fill).H(ui.Px(1)).Bg(th.Border)

			ui.Scope(c, func(sc *ui.Ctx) {
				doc := docState.Get(sc)
				isStreaming := streaming.Get(sc)
				view.Document(sc, doc, view.Options{
					Theme:           th,
					Controller:      &ctrl,
					Streaming:       isStreaming,
					MaxContentWidth: 780,
				}).Fill()
			})
		})
	})

	etch.App.WhenReady(func() {
		if _, err := etch.NewWindow(etch.WindowOptions{
			Title:           "Etch Streaming Markdown Chat",
			Width:           920,
			Height:          700,
			BackgroundColor: "light-dark(#ffffff, #14171d)",
			Content:         rootView.Content(),
		}); err != nil {
			log.Fatal(err)
		}
	})
	log.Fatal(etch.App.Run())
}

func splitStreamTokens(s string) []string {
	var out []string
	var cur strings.Builder
	for i := 0; i < len(s); i++ {
		cur.WriteByte(s[i])
		if s[i] == ' ' || s[i] == '\n' || cur.Len() >= 6 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}
