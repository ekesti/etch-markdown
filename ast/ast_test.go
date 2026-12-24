package ast_test

import (
	"testing"

	"ekesti.dev/etch-markdown/ast"
)

func TestSpan(t *testing.T) {
	t.Parallel()
	s := ast.Span{Start: 2, End: 7}
	if !s.IsValid() || s.Empty() || s.Len() != 5 {
		t.Fatalf("unexpected span metrics: %+v", s)
	}
	if !s.Contains(2) || !s.Contains(6) || s.Contains(7) || s.Contains(1) {
		t.Fatalf("unexpected Contains behavior for %+v", s)
	}
	if got := s.Slice("0123456789"); got != "23456" {
		t.Fatalf("Slice = %q, want %q", got, "23456")
	}
	clamped := ast.Span{Start: -3, End: 100}
	if got := clamped.Slice("hello"); got != "hello" {
		t.Fatalf("clamped Slice = %q, want %q", got, "hello")
	}
}

func TestSlugAndSlugger(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"Hello World":       "hello-world",
		"API v2.0 (Beta!)":  "api-v20-beta",
		"foo_bar -- baz":    "foo_bar----baz",
		"  Leading & End  ": "leading--end",
		"Café & Naïve":      "café--naïve",
		"123 Numbers":       "123-numbers",
		"---":               "---",
		"":                  "",
	}
	for in, want := range cases {
		if got := ast.Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}

	g := ast.NewSlugger()
	if got := g.Slug("Install"); got != "install" {
		t.Fatalf("1st = %q", got)
	}
	if got := g.Slug("Install"); got != "install-1" {
		t.Fatalf("2nd = %q", got)
	}
	if got := g.Slug("Install"); got != "install-2" {
		t.Fatalf("3rd = %q", got)
	}
	g.Reset()
	if got := g.Slug("Install"); got != "install" {
		t.Fatalf("after Reset = %q", got)
	}
}

func TestParseCalloutKind(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in   string
		want ast.CalloutKind
		ok   bool
	}{
		{"NOTE", ast.CalloutNote, true},
		{"tip", ast.CalloutTip, true},
		{"Important", ast.CalloutImportant, true},
		{"WARNING", ast.CalloutWarning, true},
		{"caution", ast.CalloutCaution, true},
		{"unknown", 0, false},
	} {
		got, ok := ast.ParseCalloutKind(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("ParseCalloutKind(%q) = (%v, %v), want (%v, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestExtractionHelpersAndBlockKey(t *testing.T) {
	t.Parallel()
	doc := &ast.Document{
		Frontmatter: &ast.Frontmatter{
			Format: ast.FrontmatterYAML,
			Raw:    "title: Demo",
			Fields: []ast.FrontmatterField{{Key: "title", Value: "Demo"}},
		},
		Blocks: []ast.Block{
			&ast.Heading{
				Level: 1,
				Slug:  "intro",
				Children: []ast.Inline{
					&ast.Text{Value: "Intro "},
					&ast.CodeSpan{Code: "v1"},
				},
				Span: ast.Span{Start: 0, End: 10},
			},
			&ast.Paragraph{
				Children: []ast.Inline{
					&ast.Link{
						Dest:     "https://ekesti.dev",
						Children: []ast.Inline{&ast.Text{Value: "Ekesti"}},
						Span:     ast.Span{Start: 12, End: 40},
					},
					&ast.Text{Value: " and "},
					&ast.MathInline{Tex: "x^2", Delimiter: "$", Span: ast.Span{Start: 45, End: 50}},
					&ast.Image{Dest: "logo.png", Alt: "Logo", Span: ast.Span{Start: 51, End: 68}},
				},
				Span: ast.Span{Start: 12, End: 68},
			},
			&ast.CodeBlock{Lang: "go", Info: "go", Code: "package main\n", Fenced: true},
			&ast.MathBlock{Tex: `\int_0^1 x\,dx`, Delimiter: "$$", Tag: "1"},
			&ast.List{
				Items: []*ast.ListItem{
					{Task: true, Checked: true, TaskIndex: 0},
					{Task: true, Checked: false, TaskIndex: 1},
				},
			},
		},
	}

	toc := doc.TOC()
	if len(toc) != 1 || toc[0].Title != "Intro v1" || toc[0].Slug != "intro" || toc[0].Level != 1 {
		t.Fatalf("unexpected TOC: %+v", toc)
	}
	links := doc.Links()
	if len(links) != 2 || links[0].Dest != "https://ekesti.dev" || links[0].IsImage || !links[1].IsImage || links[1].Text != "Logo" {
		t.Fatalf("unexpected Links: %+v", links)
	}
	codes := doc.CodeBlocks()
	if len(codes) != 1 || codes[0].Lang != "go" {
		t.Fatalf("unexpected CodeBlocks: %+v", codes)
	}
	math := doc.Math()
	if len(math) != 2 || math[0].Display || math[0].Tex != "x^2" || !math[1].Display || math[1].Tag != "1" {
		t.Fatalf("unexpected Math: %+v", math)
	}
	if doc.TaskCount() != 2 {
		t.Fatalf("TaskCount = %d, want 2", doc.TaskCount())
	}

	k0 := doc.BlockKey(0)
	k1 := doc.BlockKey(1)
	if k0 == 0 || k1 == 0 || k0 == k1 {
		t.Fatalf("unexpected block keys: k0=%d k1=%d", k0, k1)
	}
	if doc.BlockKey(0) != k0 {
		t.Fatalf("BlockKey not deterministic")
	}
	if doc.BlockKey(-1) != 0 || doc.BlockKey(99) != 0 {
		t.Fatalf("out-of-range BlockKey must be 0")
	}
}
