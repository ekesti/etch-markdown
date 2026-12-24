package parser_test

import (
	"strings"
	"sync"
	"testing"

	"ekesti.dev/etch-markdown/ast"
	"ekesti.dev/etch-markdown/parser"
)

func TestStreamParserBlockStabilityAndParity(t *testing.T) {
	t.Parallel()

	fullSrc := `---
title: Streaming Test
---

# Title

First paragraph with **bold** and $x^2$.

` + "```go\npackage main\n\nfunc hi() {}\n```" + `

$$
\frac{-b \pm \sqrt{b^2 - 4ac}}{2a}
$$

> [!NOTE]
> Streamed callout body.

- [x] Step 1
- [ ] Step 2

# Title

Final paragraph with [ref][r] and footnote[^1].

[r]: https://ekesti.dev
[^1]: Footnote body.
`
	sp := parser.NewStreamParser()
	var prevStable []ast.Block
	var prevHashes []uint64
	sawStableBeforeEnd := false

	// Feed 7-byte chunks to simulate live LLM token streaming.
	const step = 7
	for pos := 0; pos < len(fullSrc); pos += step {
		end := min(pos+step, len(fullSrc))
		doc := sp.Write(fullSrc[pos:end])
		stable := sp.StableBlockCount()
		if doc.StableCount != stable {
			t.Fatalf("doc.StableCount=%d != sp.StableBlockCount()=%d", doc.StableCount, stable)
		}
		if stable > 0 && end < len(fullSrc) {
			sawStableBeforeEnd = true
		}
		// Before the late [r] / [^1] definitions arrive, every previously committed
		// block must remain pointer-identical and hash-identical!
		if !strings.Contains(fullSrc[:end], "[r]:") && !strings.Contains(fullSrc[:end], "[^1]:") {
			for i := 0; i < len(prevStable) && i < stable; i++ {
				if doc.Blocks[i] != prevStable[i] {
					t.Fatalf("stable block %d pointer changed at offset %d", i, end)
				}
				if doc.BlockKey(i) != prevHashes[i] {
					t.Fatalf("stable block %d hash changed at offset %d", i, end)
				}
			}
			prevStable = append([]ast.Block(nil), doc.Blocks[:stable]...)
			prevHashes = append([]uint64(nil), doc.BlockHashes[:stable]...)
		}
	}

	if !sawStableBeforeEnd {
		t.Fatal("expected leading blocks to stabilize before end of stream")
	}

	finalStream := sp.Finish()
	staticDoc := parser.Parse(fullSrc)

	if sp.StableBlockCount() != len(finalStream.Blocks) {
		t.Fatalf("after Finish: StableBlockCount=%d, want %d", sp.StableBlockCount(), len(finalStream.Blocks))
	}
	if len(finalStream.Blocks) != len(staticDoc.Blocks) {
		t.Fatalf("block count mismatch: stream=%d static=%d", len(finalStream.Blocks), len(staticDoc.Blocks))
	}
	if (finalStream.Frontmatter == nil) != (staticDoc.Frontmatter == nil) {
		t.Fatalf("frontmatter mismatch: stream=%+v static=%+v", finalStream.Frontmatter, staticDoc.Frontmatter)
	}
	for i := range staticDoc.Blocks {
		if finalStream.BlockKey(i) != staticDoc.BlockKey(i) {
			t.Errorf("block %d hash mismatch: stream=%d (%s) static=%d (%s)",
				i, finalStream.BlockKey(i), finalStream.Blocks[i].BlockKind(),
				staticDoc.BlockKey(i), staticDoc.Blocks[i].BlockKind())
		}
	}
	// Duplicate headings must match static slugs ("title", "title-1").
	toc := finalStream.TOC()
	if len(toc) != 2 || toc[0].Slug != "title" || toc[1].Slug != "title-1" {
		t.Fatalf("stream TOC mismatch: %+v", toc)
	}
	// Late reference link and footnote must be resolved.
	if len(finalStream.Links()) != len(staticDoc.Links()) || len(finalStream.FootnoteOrder) != 1 {
		t.Fatalf("late ref/footnote mismatch: links=%+v footnotes=%+v", finalStream.Links(), finalStream.FootnoteOrder)
	}

	// Reset clears everything cleanly.
	sp.Reset()
	if sp.StableBlockCount() != 0 || sp.Source() != "" || len(sp.Document().Blocks) != 0 {
		t.Fatalf("Reset did not clear state")
	}
}

func TestStreamParserPointerStabilityWithoutLateDefs(t *testing.T) {
	t.Parallel()

	chunks := []string{
		"# Header\n\n",
		"First ",
		"paragraph.\n\n",
		"```go\n",
		"fmt.Println(1)\n",
		"```\n\n",
		"Streaming tail ",
		"still growing...",
	}
	sp := parser.NewStreamParser()
	doc1 := sp.Write(chunks[0])
	if sp.StableBlockCount() != 1 {
		t.Fatalf("expected heading to stabilize after blank line, got StableBlockCount=%d", sp.StableBlockCount())
	}
	headerPtr := doc1.Blocks[0]
	headerKey := doc1.BlockKey(0)

	for _, c := range chunks[1:] {
		doc := sp.Write(c)
		if doc.Blocks[0] != headerPtr || doc.BlockKey(0) != headerKey {
			t.Fatalf("heading pointer/key changed while streaming chunk %q", c)
		}
	}
	doc := sp.Document()
	if sp.StableBlockCount() != 3 {
		t.Fatalf("expected 3 stable blocks before active tail, got %d (total=%d)", sp.StableBlockCount(), len(doc.Blocks))
	}
	codePtr := doc.Blocks[2]
	docNext := sp.Write(" more tokens!")
	if docNext.Blocks[2] != codePtr {
		t.Fatalf("completed fenced code block was rebuilt while streaming tail paragraph")
	}
}

func TestStreamParserConcurrentAccess(t *testing.T) {
	t.Parallel()
	sp := parser.NewStreamParser()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			sp.Write("## Heading\n\nParagraph with $x^2$.\n\n")
		}
		sp.Finish()
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			doc := sp.Document()
			_ = sp.StableBlockCount()
			_ = sp.Source()
			if doc != nil {
				for k := range doc.Blocks {
					_ = doc.BlockKey(k)
				}
			}
		}
	}()
	wg.Wait()
	if got := len(sp.Document().Blocks); got != 100 {
		t.Fatalf("concurrent final block count = %d, want 100", got)
	}
}

func TestStreamParserSplitCRLFAndNullBytes(t *testing.T) {
	t.Parallel()

	// Split CRLF boundaries across chunks, including right after a stabilized block!
	chunks := []string{
		"# Title\r",
		"\n\r",
		"\nFirst line\r",
		"\nSecond line with [link](https://example.com)\r",
		"\n\r",
		"\nFinal \x00 para\r",
		"\n",
	}
	sp := parser.NewStreamParser()
	var titlePtr ast.Block
	for idx, c := range chunks {
		doc := sp.Write(c)
		if idx == 2 && sp.StableBlockCount() >= 1 {
			titlePtr = doc.Blocks[0]
		}
		if titlePtr != nil && doc.Blocks[0] != titlePtr {
			t.Fatalf("heading pointer changed at chunk %d (%q)", idx, c)
		}
	}
	final := sp.Finish()
	want := parser.Parse(strings.Join(chunks, ""))

	if final.Source != want.Source {
		t.Fatalf("Source mismatch:\nstream=%q\nstatic=%q", final.Source, want.Source)
	}
	if len(final.Blocks) != len(want.Blocks) {
		t.Fatalf("block count stream=%d static=%d", len(final.Blocks), len(want.Blocks))
	}
	for i := range want.Blocks {
		if final.BlockKey(i) != want.BlockKey(i) {
			t.Errorf("block %d hash mismatch: stream=%d static=%d", i, final.BlockKey(i), want.BlockKey(i))
		}
		if final.Blocks[i].SourceSpan() != want.Blocks[i].SourceSpan() {
			t.Errorf("block %d span mismatch: stream=%+v static=%+v", i, final.Blocks[i].SourceSpan(), want.Blocks[i].SourceSpan())
		}
	}
	links := final.Links()
	if len(links) != 1 || links[0].Span.Slice(final.Source) != "[link](https://example.com)" {
		t.Fatalf("stream link span mismatch: %+v slice=%q", links, links[0].Span.Slice(final.Source))
	}
}

func BenchmarkStreamParserTokens(b *testing.B) {
	var chunks []string
	for i := 0; i < 20; i++ {
		chunks = append(chunks, "## Heading\n\n", "Streaming ", "some ", "**markdown** ", "with $x^2$.\n\n")
	}
	b.ResetTimer()
	for b.Loop() {
		sp := parser.NewStreamParser()
		for _, c := range chunks {
			sp.Write(c)
		}
		sp.Finish()
	}
}
