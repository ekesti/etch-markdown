package view_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"ekesti.dev/etch-markdown/parser"
	"ekesti.dev/etch-markdown/view"
	"ekesti.dev/etch/ui"
	"ekesti.dev/etch/ui/uitest"
)

func BenchmarkViewScrollFrame(b *testing.B) {
	var sb strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&sb, "## Section %d\n\nParagraph %d with **bold**, `code`, and math $x_%d^2$.\n\n", i, i, i)
	}
	doc := parser.Parse(sb.String())
	var ctrl view.Controller
	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Box(c).Fill().Body(func() {
			view.Document(c, doc, view.Options{Controller: &ctrl}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   900,
		Height:  640,
		Backend: uitest.BackendNoop,
	})
	if err != nil {
		b.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()
	tv.StepFrame(16 * time.Millisecond)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ctrl.SetScrollY(float32((i * 17) % 1200))
		tv.StepFrame(16 * time.Millisecond)
	}
}

func BenchmarkViewStreamingAppend(b *testing.B) {
	sp := parser.NewStreamParser()
	sp.Write("# Streaming Benchmark\n\nIntro paragraph.\n\n```go\nfunc f() int { return 42 }\n```\n\n")
	docState := ui.NewState(sp.Write("Live chunk: "))

	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		doc := docState.Get(c)
		ui.Box(c).Fill().Body(func() {
			view.Document(c, doc, view.Options{Streaming: true}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   800,
		Height:  600,
		Backend: uitest.BackendNoop,
	})
	if err != nil {
		b.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()
	tv.StepFrame(16 * time.Millisecond)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%64 == 0 {
			sp.Reset()
			sp.Write("# Streaming Benchmark\n\nIntro paragraph.\n\n```go\nfunc f() int { return 42 }\n```\n\n")
		}
		docState.Set(sp.Write("token "))
		tv.StepFrame(16 * time.Millisecond)
	}
}
