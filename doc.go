// Package etchmarkdown is the root module documentation package for
// ekesti.dev/etch-markdown, a strictly layered, headless-first Markdown
// parser, math engine, and Etch viewer.
//
// Packages:
//   - ast: immutable Markdown AST with source byte spans, GitHub slugs, and extraction helpers (stdlib only).
//   - parser: pure-Go CommonMark + GFM + math + alerts + footnotes + frontmatter parser and incremental StreamParser.
//   - math: TeX/LaTeX display and inline math renderer for Etch Canvas powered by github.com/caelyreth/untie.
//   - view: headless-first Etch Markdown viewer with Limn syntax highlighting, Untie math, streaming support, and *Parts overrides.
package etchmarkdown
