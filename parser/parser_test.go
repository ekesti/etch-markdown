package parser_test

import (
	"fmt"
	"strings"
	"testing"

	"ekesti.dev/etch-markdown/ast"
	"ekesti.dev/etch-markdown/parser"
)

func TestFrontmatterYAMLAndTOML(t *testing.T) {
	t.Parallel()

	yamlSrc := "---\ntitle: \"Hello Etch\"\nauthor: Caelyreth\ntags: [go, ui]\n---\n\n# Body\n"
	doc := parser.Parse(yamlSrc)
	if doc.Frontmatter == nil {
		t.Fatal("expected YAML frontmatter")
	}
	if doc.Frontmatter.Format != ast.FrontmatterYAML {
		t.Fatalf("Format = %v, want YAML", doc.Frontmatter.Format)
	}
	if len(doc.Frontmatter.Fields) != 3 || doc.Frontmatter.Fields[0].Key != "title" || doc.Frontmatter.Fields[0].Value != "Hello Etch" {
		t.Fatalf("unexpected YAML fields: %+v", doc.Frontmatter.Fields)
	}
	if len(doc.Blocks) != 1 {
		t.Fatalf("len(Blocks) = %d, want 1", len(doc.Blocks))
	}
	h, ok := doc.Blocks[0].(*ast.Heading)
	if !ok || h.Level != 1 || ast.PlainText(h.Children) != "Body" {
		t.Fatalf("unexpected heading after YAML frontmatter: %+v", doc.Blocks[0])
	}

	tomlSrc := "+++\ntitle = \"Spec\"\nversion = \"1.0\"\n+++\nParagraph\n"
	doc2 := parser.Parse(tomlSrc)
	if doc2.Frontmatter == nil || doc2.Frontmatter.Format != ast.FrontmatterTOML {
		t.Fatalf("expected TOML frontmatter, got %+v", doc2.Frontmatter)
	}
	if len(doc2.Frontmatter.Fields) != 2 || doc2.Frontmatter.Fields[0].Value != "Spec" {
		t.Fatalf("unexpected TOML fields: %+v", doc2.Frontmatter.Fields)
	}
	if len(doc2.Blocks) != 1 || doc2.Blocks[0].BlockKind() != ast.BlockParagraph {
		t.Fatalf("unexpected blocks after TOML frontmatter: %+v", doc2.Blocks)
	}

	// Unclosed --- is treated as ThematicBreak, not frontmatter.
	hrDoc := parser.Parse("---\n\nJust a rule\n")
	if hrDoc.Frontmatter != nil {
		t.Fatalf("unclosed --- should not be frontmatter: %+v", hrDoc.Frontmatter)
	}
	if len(hrDoc.Blocks) != 2 || hrDoc.Blocks[0].BlockKind() != ast.BlockThematicBreak {
		t.Fatalf("expected ThematicBreak + Paragraph, got %+v", hrDoc.Blocks)
	}
}

func TestHeadingsAndSlugs(t *testing.T) {
	t.Parallel()
	src := `# Intro
## Intro
### API ` + "`v2`" + ` ###
Setext One
==========
Setext Two
----------
`
	doc := parser.Parse(src)
	toc := doc.TOC()
	if len(toc) != 5 {
		t.Fatalf("len(TOC) = %d, want 5: %+v", len(toc), toc)
	}
	wantSlugs := []string{"intro", "intro-1", "api-v2", "setext-one", "setext-two"}
	wantLevels := []int{1, 2, 3, 1, 2}
	for i := range toc {
		if toc[i].Slug != wantSlugs[i] || toc[i].Level != wantLevels[i] {
			t.Errorf("TOC[%d] = (level=%d slug=%q), want (level=%d slug=%q)",
				i, toc[i].Level, toc[i].Slug, wantLevels[i], wantSlugs[i])
		}
	}
	if !doc.Headings()[3].Setext || !doc.Headings()[4].Setext {
		t.Fatalf("expected Setext flags on headings 3 and 4")
	}
}

func TestCodeBlocksFencedAndIndented(t *testing.T) {
	t.Parallel()
	src := "```go title=\"main.go\" linenos\npackage main\n\nfunc main() {}\n```\n\n~~~\nhello\n~~~\n\n    indented()\n    line2()\n"
	doc := parser.Parse(src)
	codes := doc.CodeBlocks()
	if len(codes) != 3 {
		t.Fatalf("len(CodeBlocks) = %d, want 3", len(codes))
	}
	if !codes[0].Fenced || codes[0].Lang != "go" || codes[0].Meta != `title="main.go" linenos` || !strings.Contains(codes[0].Code, "func main()") {
		t.Fatalf("unexpected fenced code[0]: %+v", codes[0])
	}
	if !codes[1].Fenced || codes[1].FenceChar != '~' || codes[1].Code != "hello\n" {
		t.Fatalf("unexpected tilde code[1]: %+v", codes[1])
	}
	if codes[2].Fenced || codes[2].Code != "indented()\nline2()\n" {
		t.Fatalf("unexpected indented code[2]: %+v", codes[2])
	}
}

func TestDisplayAndInlineMathAndCurrencyGuard(t *testing.T) {
	t.Parallel()

	// Display math: multi-line $$, single-line $$, and \[...\] with \tag
	src := `$$
\int_0^\infty e^{-x^2}\,dx = \frac{\sqrt{\pi}}{2} \tag{1}
$$

$$E = mc^2$$

\[
\sum_{n=1}^{\infty} \frac{1}{n^2} = \frac{\pi^2}{6} \tag{2}
\]

Inline $x^2 + y^2 = z^2$ and \(\alpha + \beta\).
`
	doc := parser.Parse(src)
	maths := doc.Math()
	if len(maths) != 5 {
		t.Fatalf("len(Math) = %d, want 5: %+v", len(maths), maths)
	}
	if !maths[0].Display || maths[0].Tag != "1" || !strings.Contains(maths[0].Tex, `\int_0^\infty`) {
		t.Fatalf("unexpected display math[0]: %+v", maths[0])
	}
	if !maths[1].Display || maths[1].Tex != "E = mc^2" {
		t.Fatalf("unexpected display math[1]: %+v", maths[1])
	}
	if !maths[2].Display || maths[2].Tag != "2" || !strings.Contains(maths[2].Tex, `\sum_{n=1}^{\infty}`) {
		t.Fatalf("unexpected display math[2]: %+v", maths[2])
	}
	if maths[3].Display || maths[3].Tex != "x^2 + y^2 = z^2" {
		t.Fatalf("unexpected inline math[3]: %+v", maths[3])
	}
	if maths[4].Display || maths[4].Tex != `\alpha + \beta` {
		t.Fatalf("unexpected inline math[4]: %+v", maths[4])
	}

	// Currency false-positive guards! None of these should parse as math.
	currencyCases := []string{
		"It costs $5 and $10 respectively.",
		"Price range is $10-$20 or $100/$200.",
		"Total: $5.00, tax $0.50, tip $1.00.",
		"You owe $50 today.",
		"Between $100 and $200 in savings.",
		"Compare 5$ and 10$ here.",
		`Escaped \$x + y\$ is literal.`,
		"Space after $ x + y $ is not math.",
	}
	for _, tc := range currencyCases {
		d := parser.Parse(tc)
		if m := d.Math(); len(m) != 0 {
			t.Errorf("currency false positive for %q: parsed math %+v", tc, m)
		}
	}

	// Valid edge-case inline math MUST still parse!
	validMathCases := []struct {
		src  string
		want string
	}{
		{"Value ($x$) in parens.", "x"},
		{"Compute $1 + 2 = 3$.", "1 + 2 = 3"},
		{"Matrix $A_{ij}$ and $B_{jk}$.", "A_{ij}"},
		{`Escaped dollar inside math: $\$5 + x$.`, `\$5 + x`},
	}
	for _, tc := range validMathCases {
		d := parser.Parse(tc.src)
		m := d.Math()
		if len(m) == 0 || m[0].Tex != tc.want {
			t.Errorf("valid math failed for %q: got %+v, want %q", tc.src, m, tc.want)
		}
	}
}

func TestGFMTables(t *testing.T) {
	t.Parallel()
	src := `| Name | Align | Value |
| :--- | :---: | ---: |
| Alpha | **bold** | ` + "`a\\|b`" + ` |
| Escaped \| pipe | $x^2$ | 42 |
`
	doc := parser.Parse(src)
	if len(doc.Blocks) != 1 {
		t.Fatalf("len(Blocks) = %d, want 1", len(doc.Blocks))
	}
	tbl, ok := doc.Blocks[0].(*ast.Table)
	if !ok {
		t.Fatalf("expected *ast.Table, got %T", doc.Blocks[0])
	}
	if len(tbl.Aligns) != 3 || tbl.Aligns[0] != ast.AlignLeft || tbl.Aligns[1] != ast.AlignCenter || tbl.Aligns[2] != ast.AlignRight {
		t.Fatalf("unexpected aligns: %+v", tbl.Aligns)
	}
	if len(tbl.Rows) != 2 {
		t.Fatalf("len(Rows) = %d, want 2", len(tbl.Rows))
	}
	if got := ast.PlainText(tbl.Rows[0].Cells[2].Children); got != "a|b" {
		t.Fatalf("code span pipe cell = %q, want %q", got, "a|b")
	}
	if got := ast.PlainText(tbl.Rows[1].Cells[0].Children); got != "Escaped | pipe" {
		t.Fatalf("escaped pipe cell = %q, want %q", got, "Escaped | pipe")
	}
}

func TestListsAndTaskLists(t *testing.T) {
	t.Parallel()
	src := `- [x] First task
- [ ] Second task
  - [X] Nested task
- Regular item

3. Ordered start
4. Ordered next
`
	doc := parser.Parse(src)
	if len(doc.Blocks) != 2 {
		t.Fatalf("len(Blocks) = %d, want 2", len(doc.Blocks))
	}
	ul := doc.Blocks[0].(*ast.List)
	if ul.Ordered || len(ul.Items) != 3 {
		t.Fatalf("unexpected ul: %+v", ul)
	}
	if !ul.Items[0].Task || !ul.Items[0].Checked || ul.Items[0].TaskIndex != 0 {
		t.Fatalf("unexpected item[0]: %+v", ul.Items[0])
	}
	if !ul.Items[1].Task || ul.Items[1].Checked || ul.Items[1].TaskIndex != 1 {
		t.Fatalf("unexpected item[1]: %+v", ul.Items[1])
	}
	nested := ul.Items[1].Blocks[1].(*ast.List)
	if !nested.Items[0].Task || !nested.Items[0].Checked || nested.Items[0].TaskIndex != 2 {
		t.Fatalf("unexpected nested task: %+v", nested.Items[0])
	}
	if ul.Items[2].Task || ul.Items[2].TaskIndex != -1 {
		t.Fatalf("unexpected regular item: %+v", ul.Items[2])
	}
	if doc.TaskCount() != 3 {
		t.Fatalf("TaskCount = %d, want 3", doc.TaskCount())
	}

	ol := doc.Blocks[1].(*ast.List)
	if !ol.Ordered || ol.Start != 3 || ol.Delimiter != '.' || len(ol.Items) != 2 {
		t.Fatalf("unexpected ol: %+v", ol)
	}
}

func TestCalloutsAndBlockquotes(t *testing.T) {
	t.Parallel()
	src := `> [!WARNING] Watch Out
> Be careful with **nil** pointers.
>
> Second paragraph.

> Plain quote
`
	doc := parser.Parse(src)
	if len(doc.Blocks) != 2 {
		t.Fatalf("len(Blocks) = %d, want 2", len(doc.Blocks))
	}
	c, ok := doc.Blocks[0].(*ast.Callout)
	if !ok || c.Kind != ast.CalloutWarning || c.Title != "Watch Out" || len(c.Blocks) != 2 {
		t.Fatalf("unexpected callout: %+v", doc.Blocks[0])
	}
	bq, ok := doc.Blocks[1].(*ast.Blockquote)
	if !ok || len(bq.Blocks) != 1 {
		t.Fatalf("unexpected blockquote: %+v", doc.Blocks[1])
	}
}

func TestFootnotesAndReferenceLinks(t *testing.T) {
	t.Parallel()
	src := `Read [Etch][etch-link] and check note[^second] then[^first].

[^first]: First footnote body.
    Second line of first footnote.

[^second]: Second footnote with [inline](https://example.com).

[etch-link]: https://ekesti.dev "Ekesti Home"
`
	doc := parser.Parse(src)
	links := doc.Links()
	if len(links) != 2 {
		t.Fatalf("len(Links) = %d, want 2: %+v", len(links), links)
	}
	if links[0].Dest != "https://ekesti.dev" || links[0].Title != "Ekesti Home" {
		t.Fatalf("unexpected ref link: %+v", links[0])
	}
	// Footnotes should be numbered in order of first reference: second=1, first=2.
	if len(doc.FootnoteOrder) != 2 || doc.FootnoteOrder[0] != "second" || doc.FootnoteOrder[1] != "first" {
		t.Fatalf("unexpected FootnoteOrder: %+v", doc.FootnoteOrder)
	}
	if doc.Footnotes["second"].Index != 1 || doc.Footnotes["first"].Index != 2 {
		t.Fatalf("unexpected footnote indices: second=%d first=%d",
			doc.Footnotes["second"].Index, doc.Footnotes["first"].Index)
	}
}

func TestInlineFormattingEntitiesAutolinksAndSpans(t *testing.T) {
	t.Parallel()
	src := `foo_bar_baz *em* **strong** ***both*** ~~del~~ ==mark== &copy; &#65; &#x42; https://ekesti.dev/docs. <user@example.com>`
	inlines := parser.ParseInlines(src)

	var kinds []ast.InlineKind
	for _, n := range inlines {
		kinds = append(kinds, n.InlineKind())
	}
	// Ensure intraword underscores stayed literal text and formatting nodes parsed.
	plain := ast.PlainText(inlines)
	if !strings.HasPrefix(plain, "foo_bar_baz em strong both del mark © A B https://ekesti.dev/docs. user@example.com") {
		t.Fatalf("unexpected PlainText: %q (kinds=%v)", plain, kinds)
	}

	// Verify exact source spans for links & autolinks!
	doc := parser.Parse(src)
	links := doc.Links()
	if len(links) != 2 {
		t.Fatalf("expected 2 autolinks, got %+v", links)
	}
	if links[0].Dest != "https://ekesti.dev/docs" || links[0].Span.Slice(src) != "https://ekesti.dev/docs" {
		t.Fatalf("autolink[0] span mismatch: %+v slice=%q", links[0], links[0].Span.Slice(src))
	}
	if links[1].Dest != "mailto:user@example.com" || links[1].Span.Slice(src) != "<user@example.com>" {
		t.Fatalf("autolink[1] span mismatch: %+v slice=%q", links[1], links[1].Span.Slice(src))
	}
}

func TestDefinitionListAndHTMLBlock(t *testing.T) {
	t.Parallel()
	src := `Etch
: Fast immediate-ish Go UI framework.
: Zero-GC hot path.

<div align="center">
  <img src="logo.png" alt="Logo" />
</div>
`
	doc := parser.Parse(src)
	if len(doc.Blocks) != 2 {
		t.Fatalf("len(Blocks) = %d, want 2", len(doc.Blocks))
	}
	dl, ok := doc.Blocks[0].(*ast.DefinitionList)
	if !ok || len(dl.Items) != 1 || len(dl.Items[0].Definitions) != 2 {
		t.Fatalf("unexpected definition list: %+v", doc.Blocks[0])
	}
	if got := ast.PlainText(dl.Items[0].Term); got != "Etch" {
		t.Fatalf("term = %q, want Etch", got)
	}
	hb, ok := doc.Blocks[1].(*ast.HTMLBlock)
	if !ok || hb.Rule != 6 || !strings.Contains(hb.Raw, `align="center"`) {
		t.Fatalf("unexpected HTMLBlock: %+v", doc.Blocks[1])
	}
}

func TestAdversarialInputsDoNotPanic(t *testing.T) {
	t.Parallel()
	cases := []string{
		"",
		"\x00\r\n\r",
		strings.Repeat("> ", 200) + "deep",
		strings.Repeat("- ", 200) + "deep",
		strings.Repeat("*", 1000),
		strings.Repeat("[", 500) + strings.Repeat("]", 500),
		strings.Repeat("`", 200) + "code",
		"$$ unclosed math",
		"```go\nunclosed code",
		"<!-- unclosed comment",
		"![alt](https://example.com/(a(b(c))))",
		"| a | b |\n| - | - |\n| 1 |\n",
	}
	for i, tc := range cases {
		doc := parser.Parse(tc)
		if doc == nil {
			t.Fatalf("case %d returned nil document", i)
		}
	}
}

func TestCommonMarkAndGFMEdgeCases(t *testing.T) {
	t.Parallel()

	// 1. Image nested inside link (GitHub README badges!)
	badgeDoc := parser.Parse(`[![Build Status](https://img.shields.io/badge/build-passing-green)](https://ci.example.com "CI")`)
	links := badgeDoc.Links()
	if len(links) != 2 {
		t.Fatalf("badge Links = %+v, want 2 (link + image)", links)
	}
	if links[0].IsImage || links[0].Dest != "https://ci.example.com" || links[0].Title != "CI" {
		t.Fatalf("badge outer link mismatch: %+v", links[0])
	}
	if !links[1].IsImage || links[1].Dest != "https://img.shields.io/badge/build-passing-green" || links[1].Text != "Build Status" {
		t.Fatalf("badge inner image mismatch: %+v", links[1])
	}

	// 2. Balanced parentheses in URLs & GFM autolinks inside parens
	urlDoc := parser.Parse(`See [Go](https://en.wikipedia.org/wiki/Go_(programming_language)) and (https://ekesti.dev/docs) and https://en.wikipedia.org/wiki/C_(lang).`)
	urlLinks := urlDoc.Links()
	if len(urlLinks) != 3 {
		t.Fatalf("urlLinks = %+v, want 3", urlLinks)
	}
	if urlLinks[0].Dest != "https://en.wikipedia.org/wiki/Go_(programming_language)" {
		t.Errorf("balanced paren link = %q", urlLinks[0].Dest)
	}
	if urlLinks[1].Dest != "https://ekesti.dev/docs" {
		t.Errorf("autolink inside parens = %q", urlLinks[1].Dest)
	}
	if urlLinks[2].Dest != "https://en.wikipedia.org/wiki/C_(lang)" {
		t.Errorf("autolink with balanced parens = %q", urlLinks[2].Dest)
	}

	// 3. Angle-bracket link destinations with spaces
	angleDoc := parser.Parse(`[space link](<https://example.com/my file.pdf> "PDF")`)
	if l := angleDoc.Links(); len(l) != 1 || l[0].Dest != "https://example.com/my file.pdf" || l[0].Title != "PDF" {
		t.Fatalf("angle dest mismatch: %+v", l)
	}

	// 4. Math inside code spans MUST remain CodeSpan, not MathInline!
	codeMathDoc := parser.Parse("Use `$x^2$` or ``$$a+b$$`` in prose.")
	if m := codeMathDoc.Math(); len(m) != 0 {
		t.Fatalf("code span parsed as math: %+v", m)
	}

	// 5. Tight vs loose lists and nested blockquotes
	listDoc := parser.Parse("- tight1\n- tight2\n\n* loose1\n\n* loose2\n")
	if len(listDoc.Blocks) != 2 {
		t.Fatalf("expected 2 lists, got %d", len(listDoc.Blocks))
	}
	if !listDoc.Blocks[0].(*ast.List).Tight {
		t.Errorf("first list should be tight")
	}
	if listDoc.Blocks[1].(*ast.List).Tight {
		t.Errorf("second list should be loose")
	}

	// 6. Hard breaks (backslash + newline, and 2 trailing spaces + newline)
	hbInlines := parser.ParseInlines("line1\\\nline2  \nline3\nline4")
	hardCount, softCount := 0, 0
	for _, n := range hbInlines {
		switch n.(type) {
		case *ast.HardBreak:
			hardCount++
		case *ast.SoftBreak:
			softCount++
		}
	}
	if hardCount != 2 || softCount != 1 {
		t.Fatalf("breaks: hard=%d soft=%d, want hard=2 soft=1", hardCount, softCount)
	}

	// 7. All 5 GitHub callout kinds
	for _, kind := range []struct {
		raw  string
		want ast.CalloutKind
	}{
		{"NOTE", ast.CalloutNote},
		{"TIP", ast.CalloutTip},
		{"IMPORTANT", ast.CalloutImportant},
		{"WARNING", ast.CalloutWarning},
		{"CAUTION", ast.CalloutCaution},
	} {
		d := parser.Parse("> [!" + kind.raw + "]\n> Body\n")
		if len(d.Blocks) != 1 {
			t.Fatalf("callout %s: len(Blocks)=%d", kind.raw, len(d.Blocks))
		}
		c, ok := d.Blocks[0].(*ast.Callout)
		if !ok || c.Kind != kind.want {
			t.Fatalf("callout %s: got %+v", kind.raw, d.Blocks[0])
		}
	}

	// 8. Code block inside blockquote and list item
	nestedDoc := parser.Parse("> ```go\n> x := 1\n> ```\n\n- item\n\n  ```rust\n  let y = 2;\n  ```\n")
	codes := nestedDoc.CodeBlocks()
	if len(codes) != 2 || codes[0].Lang != "go" || codes[1].Lang != "rust" {
		t.Fatalf("nested code blocks mismatch: %+v", codes)
	}

	// 9. CRLF normalization
	crlfDoc := parser.Parse("# Hello\r\n\r\nWorld\r\n")
	if len(crlfDoc.Blocks) != 2 || crlfDoc.TOC()[0].Slug != "hello" {
		t.Fatalf("CRLF parse failed: %+v", crlfDoc.Blocks)
	}
}

func TestMultilineContainerInlineSpans(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "blockquote line 2 link",
			src:  "> Line 1\n> See [link](https://example.com)\n",
			want: "[link](https://example.com)",
		},
		{
			name: "nested blockquote line 2 link",
			src:  "> > Line 1\n> > See [link](https://example.com)\n",
			want: "[link](https://example.com)",
		},
		{
			name: "list item line 2 link",
			src:  "- Line 1\n  See [link](https://example.com)\n",
			want: "[link](https://example.com)",
		},
		{
			name: "task list item line 2 link",
			src:  "- [x] Line 1\n  See [link](https://example.com)\n",
			want: "[link](https://example.com)",
		},
		{
			name: "multiline link across blockquote lines",
			src:  "> See [multi\n> line](https://example.com)\n",
			want: "[multi\n> line](https://example.com)",
		},
		{
			name: "indented continuation paragraph link",
			src:  "Line 1\n   See [link](https://example.com)\n",
			want: "[link](https://example.com)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := parser.Parse(tc.src)
			links := doc.Links()
			if len(links) != 1 {
				t.Fatalf("len(Links) = %d, want 1", len(links))
			}
			if got := links[0].Span.Slice(doc.Source); got != tc.want {
				t.Fatalf("Span.Slice = %q (span=%+v), want %q", got, links[0].Span, tc.want)
			}
		})
	}
}

func TestCommonMarkSpecAndHTML5Entities(t *testing.T) {
	t.Parallel()

	// 1. CommonMark 0.31.2 emphasis delimiter-run precedence & intraword rules
	emphDoc := parser.Parse("**foo *bar* baz** and foo_bar_baz and foo*bar*baz")
	if len(emphDoc.Blocks) != 1 {
		t.Fatalf("expected 1 paragraph, got %d", len(emphDoc.Blocks))
	}
	p, ok := emphDoc.Blocks[0].(*ast.Paragraph)
	if !ok {
		t.Fatalf("expected *ast.Paragraph, got %T", emphDoc.Blocks[0])
	}
	if len(p.Children) < 3 {
		t.Fatalf("unexpected inline count: %+v", p.Children)
	}
	strong, ok := p.Children[0].(*ast.Strong)
	if !ok {
		t.Fatalf("first inline = %T, want *ast.Strong", p.Children[0])
	}
	foundInnerEm := false
	for _, ch := range strong.Children {
		if em, ok := ch.(*ast.Emphasis); ok && ast.PlainText(em.Children) == "bar" {
			foundInnerEm = true
		}
	}
	if !foundInnerEm {
		t.Fatalf("nested *bar* inside **...** not found: %+v", strong.Children)
	}
	// Intraword underscore must stay literal, while intraword asterisk emphasizes.
	fullText := ast.PlainText(p.Children)
	if !strings.Contains(fullText, "foo_bar_baz") {
		t.Errorf("intraword underscore altered: %q", fullText)
	}
	foundIntrawordEm := false
	for _, inl := range p.Children {
		if em, ok := inl.(*ast.Emphasis); ok && ast.PlainText(em.Children) == "bar" {
			foundIntrawordEm = true
		}
	}
	if !foundIntrawordEm {
		t.Errorf("intraword asterisk foo*bar*baz not emphasized: %+v", p.Children)
	}

	// 2. Full HTML5 named & numeric character references
	entInlines := parser.ParseInlines("&CounterClockwiseContourIntegral; &mdash; &copy; &nbsp; &#960; &#x221E;")
	entText := ast.PlainText(entInlines)
	for _, want := range []string{"\u2233", "\u2014", "\u00a9", "\u00a0", "\u03c0", "\u221e"} {
		if !strings.Contains(entText, want) {
			t.Errorf("HTML5 entity decode missing %q in %q", want, entText)
		}
	}

	// 3. Lazy blockquote continuation (CommonMark §5.1)
	lazyDoc := parser.Parse("> first line\nlazy continuation\n")
	if len(lazyDoc.Blocks) != 1 {
		t.Fatalf("lazy blockquote blocks = %d, want 1", len(lazyDoc.Blocks))
	}
	bq, ok := lazyDoc.Blocks[0].(*ast.Blockquote)
	if !ok || len(bq.Blocks) != 1 {
		t.Fatalf("lazy blockquote structure = %+v", lazyDoc.Blocks[0])
	}
	bqPara, ok := bq.Blocks[0].(*ast.Paragraph)
	if !ok {
		t.Fatalf("lazy blockquote child = %T, want *ast.Paragraph", bq.Blocks[0])
	}
	if got := ast.PlainText(bqPara.Children); !strings.Contains(got, "first line") || !strings.Contains(got, "lazy continuation") {
		t.Errorf("lazy blockquote text = %q", got)
	}

	// 4. Indented code block vs fenced code block
	codeDoc := parser.Parse("    indented := 1\n    indented += 2\n\n```go\nfenced := 3\n```\n")
	codes := codeDoc.CodeBlocks()
	if len(codes) != 2 {
		t.Fatalf("expected 2 code blocks, got %d", len(codes))
	}
	if codes[0].Fenced || codes[0].Lang != "" || !strings.Contains(codes[0].Code, "indented := 1") {
		t.Errorf("indented code block mismatch: %+v", codes[0])
	}
	if !codes[1].Fenced || codes[1].Lang != "go" || strings.TrimSpace(codes[1].Code) != "fenced := 3" {
		t.Errorf("fenced code block mismatch: %+v", codes[1])
	}

	// 5. Backslash-escaped ASCII punctuation stays literal text
	escInlines := parser.ParseInlines(`\*not italic\* and \[not link\](https://example.com)`)
	for _, inl := range escInlines {
		switch inl.(type) {
		case *ast.Emphasis, *ast.Strong, *ast.Link:
			t.Fatalf("escaped punctuation parsed as %T: %+v", inl, escInlines)
		}
	}
	if got := ast.PlainText(escInlines); got != "*not italic* and [not link](https://example.com)" {
		t.Errorf("escaped text = %q", got)
	}
}

func BenchmarkParseLargeDoc(b *testing.B) {
	var sb strings.Builder
	sb.WriteString("---\ntitle: Benchmark Document\nauthor: Etch\n---\n\n")
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&sb, "## Section %d: Performance & Math\n\n", i+1)
		sb.WriteString("This paragraph has **bold**, *italic*, ~~strike~~, `code`, ==highlight==, ")
		sb.WriteString("a [link](https://ekesti.dev), currency $5 and $10, and inline math $E = mc^2$.\n\n")
		sb.WriteString("```go\nfunc fib(n int) int {\n\tif n < 2 { return n }\n\treturn fib(n-1) + fib(n-2)\n}\n```\n\n")
		sb.WriteString("$$\n\\int_0^1 x^n\\,dx = \\frac{1}{n+1}\n$$\n\n")
		sb.WriteString("| Col A | Col B | Col C |\n| :--- | :---: | ---: |\n| 1 | *two* | `3\\|4` |\n| 5 | $x^2$ | 6 |\n\n")
		sb.WriteString("> [!TIP]\n> Per-block memoization keeps unchanged blocks fast.\n\n")
		sb.WriteString("- [x] Done item\n- [ ] Pending item\n\n")
	}
	large := sb.String()
	b.SetBytes(int64(len(large)))
	b.ResetTimer()
	for b.Loop() {
		doc := parser.Parse(large)
		if len(doc.Blocks) == 0 {
			b.Fatal("empty doc")
		}
	}
}
