## ekesti.dev/etch-markdown

A headless-first, GPU-accelerated Markdown and LaTeX math rendering library for [Etch](https://ekesti.dev/etch), powered by [Goldmark](https://github.com/yuin/goldmark) for CommonMark/GFM parsing, [Limn](https://github.com/ekesti/limn) for syntax highlighting, and [Untie](https://github.com/caelyreth/untie) for TeX/Typst mathematical typesetting.

### Packages

- `ast` — Immutable CommonMark + GFM + Extensions Markdown AST with source spans, GitHub heading slugs, TOC/link/code/math extractors, and deterministic per-block structural hashes (standard library only).
- `parser` — Goldmark-backed CommonMark 0.31.2 and GFM parser (tables, task lists, strikethrough, autolinks, footnotes, definition lists) extended with LaTeX math (with currency guards), GitHub alerts/callouts, YAML/TOML frontmatter, highlights, and an incremental `StreamParser` for live token streaming.
- `math` — GPU-rendered TeX and Typst equations powered by `github.com/caelyreth/untie` with embedded STIX Two Math font, bounded LRU outline caching, graceful error recovery, and `math.Block` / `math.Inline` Etch components.
- `view` — Headless Etch `Markdown` and `Document` views with per-block memoization, `ThemeFromLimn`, compact hover mode, interactive task lists, Limn syntax-highlighted code blocks, baseline-aligned inline math, GFM tables, callouts, footnotes, frontmatter, accessibility roles, and customizable `*Parts` hooks.

### Install

```bash
go get ekesti.dev/etch-markdown
```

### Verification

```bash
CGO_ENABLED=0 go build ./...
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=1 go test -race -count=1 ./...
```

### Examples

- `go run ./examples/markdown-viewer`
- `go run ./examples/streaming-chat`
