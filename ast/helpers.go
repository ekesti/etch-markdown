package ast

import (
	"encoding/binary"
	"hash"
	"hash/fnv"
	"strings"
)

// TOCEntry describes one heading entry in a document's table of contents.
type TOCEntry struct {
	Level int
	Title string
	Slug  string
	Span  Span
}

// LinkInfo describes a hyperlink or image extracted from a document.
type LinkInfo struct {
	Dest       string
	Title      string
	Text       string
	IsImage    bool
	IsAutoLink bool
	Span       Span
}

// MathInfo describes a display or inline TeX expression extracted from a document.
type MathInfo struct {
	Tex     string
	Display bool
	Tag     string
	Span    Span
}

// PlainText concatenates the plain-text representation of inlines.
func PlainText(inlines []Inline) string {
	var b strings.Builder
	writePlainInlines(&b, inlines)
	return b.String()
}

func writePlainInlines(b *strings.Builder, inlines []Inline) {
	for _, n := range inlines {
		switch x := n.(type) {
		case *Text:
			b.WriteString(x.Value)
		case *SoftBreak:
			b.WriteByte(' ')
		case *HardBreak:
			b.WriteByte('\n')
		case *CodeSpan:
			b.WriteString(x.Code)
		case *Emphasis:
			writePlainInlines(b, x.Children)
		case *Strong:
			writePlainInlines(b, x.Children)
		case *Strikethrough:
			writePlainInlines(b, x.Children)
		case *Highlight:
			writePlainInlines(b, x.Children)
		case *Link:
			writePlainInlines(b, x.Children)
		case *AutoLink:
			if x.Label != "" {
				b.WriteString(x.Label)
			} else {
				b.WriteString(x.Dest)
			}
		case *Image:
			if x.Alt != "" {
				b.WriteString(x.Alt)
			} else {
				writePlainInlines(b, x.Children)
			}
		case *MathInline:
			b.WriteString(x.Tex)
		case *FootnoteRef:
			b.WriteString("[^")
			b.WriteString(x.Label)
			b.WriteByte(']')
		case *HTMLInline:
			// Raw inline HTML does not contribute visible plain text.
		}
	}
}

// BlockPlainText extracts readable plain text from a block and its descendants.
func BlockPlainText(blk Block) string {
	if blk == nil {
		return ""
	}
	var parts []string
	WalkBlocks([]Block{blk}, func(b Block) bool {
		switch x := b.(type) {
		case *Heading:
			parts = append(parts, PlainText(x.Children))
		case *Paragraph:
			parts = append(parts, PlainText(x.Children))
		case *CodeBlock:
			parts = append(parts, x.Code)
		case *MathBlock:
			parts = append(parts, x.Tex)
		case *Table:
			rowText := func(r TableRow) string {
				cells := make([]string, len(r.Cells))
				for i, c := range r.Cells {
					cells[i] = PlainText(c.Children)
				}
				return strings.Join(cells, "\t")
			}
			parts = append(parts, rowText(x.Header))
			for _, r := range x.Rows {
				parts = append(parts, rowText(r))
			}
		case *DefinitionList:
			for _, item := range x.Items {
				parts = append(parts, PlainText(item.Term))
			}
		}
		return true
	})
	return strings.Join(parts, "\n")
}

// WalkBlocks traverses blocks in depth-first pre-order. Returning false from fn
// skips descending into the current block's children.
func WalkBlocks(blocks []Block, fn func(Block) bool) {
	for _, b := range blocks {
		if b == nil {
			continue
		}
		if !fn(b) {
			continue
		}
		switch x := b.(type) {
		case *Blockquote:
			WalkBlocks(x.Blocks, fn)
		case *Callout:
			WalkBlocks(x.Blocks, fn)
		case *List:
			for _, item := range x.Items {
				if item == nil {
					continue
				}
				if fn(item) {
					WalkBlocks(item.Blocks, fn)
				}
			}
		case *ListItem:
			WalkBlocks(x.Blocks, fn)
		case *FootnoteDef:
			WalkBlocks(x.Blocks, fn)
		case *DefinitionList:
			for _, item := range x.Items {
				for _, def := range item.Definitions {
					WalkBlocks(def, fn)
				}
			}
		}
	}
}

// WalkInlines traverses inline nodes in depth-first pre-order. Returning false
// from fn skips descending into the current node's children.
func WalkInlines(inlines []Inline, fn func(Inline) bool) {
	for _, n := range inlines {
		if n == nil {
			continue
		}
		if !fn(n) {
			continue
		}
		switch x := n.(type) {
		case *Emphasis:
			WalkInlines(x.Children, fn)
		case *Strong:
			WalkInlines(x.Children, fn)
		case *Strikethrough:
			WalkInlines(x.Children, fn)
		case *Highlight:
			WalkInlines(x.Children, fn)
		case *Link:
			WalkInlines(x.Children, fn)
		case *Image:
			WalkInlines(x.Children, fn)
		}
	}
}

// walkDocumentInlines visits every inline slice contained in blocks.
func walkDocumentInlines(blocks []Block, fn func(Inline) bool) {
	WalkBlocks(blocks, func(b Block) bool {
		switch x := b.(type) {
		case *Heading:
			WalkInlines(x.Children, fn)
		case *Paragraph:
			WalkInlines(x.Children, fn)
		case *Table:
			for _, c := range x.Header.Cells {
				WalkInlines(c.Children, fn)
			}
			for _, r := range x.Rows {
				for _, c := range r.Cells {
					WalkInlines(c.Children, fn)
				}
			}
		case *DefinitionList:
			for _, item := range x.Items {
				WalkInlines(item.Term, fn)
			}
		}
		return true
	})
}

// ExtractHeadings returns all headings in document order.
func ExtractHeadings(doc *Document) []*Heading {
	if doc == nil {
		return nil
	}
	var out []*Heading
	WalkBlocks(doc.Blocks, func(b Block) bool {
		if h, ok := b.(*Heading); ok {
			out = append(out, h)
		}
		return true
	})
	return out
}

// Headings returns all headings in document order.
func (d *Document) Headings() []*Heading { return ExtractHeadings(d) }

// ExtractTOC returns the table of contents entries for all headings in doc.
func ExtractTOC(doc *Document) []TOCEntry {
	headings := ExtractHeadings(doc)
	if len(headings) == 0 {
		return nil
	}
	out := make([]TOCEntry, len(headings))
	for i, h := range headings {
		slug := h.Slug
		title := PlainText(h.Children)
		if slug == "" {
			slug = Slug(title)
		}
		out[i] = TOCEntry{
			Level: h.Level,
			Title: title,
			Slug:  slug,
			Span:  h.Span,
		}
	}
	return out
}

// TOC returns the table of contents entries for all headings in d.
func (d *Document) TOC() []TOCEntry { return ExtractTOC(d) }

// ExtractLinks returns all links, autolinks, and images in document order.
func ExtractLinks(doc *Document) []LinkInfo {
	if doc == nil {
		return nil
	}
	var out []LinkInfo
	visit := func(n Inline) bool {
		switch x := n.(type) {
		case *Link:
			out = append(out, LinkInfo{
				Dest:  x.Dest,
				Title: x.Title,
				Text:  PlainText(x.Children),
				Span:  x.Span,
			})
		case *AutoLink:
			label := x.Label
			if label == "" {
				label = x.Dest
			}
			out = append(out, LinkInfo{
				Dest:       x.Dest,
				Text:       label,
				IsAutoLink: true,
				Span:       x.Span,
			})
		case *Image:
			alt := x.Alt
			if alt == "" {
				alt = PlainText(x.Children)
			}
			out = append(out, LinkInfo{
				Dest:    x.Dest,
				Title:   x.Title,
				Text:    alt,
				IsImage: true,
				Span:    x.Span,
			})
		}
		return true
	}
	walkDocumentInlines(doc.Blocks, visit)
	for _, label := range doc.FootnoteOrder {
		if fn := doc.Footnotes[label]; fn != nil {
			walkDocumentInlines(fn.Blocks, visit)
		}
	}
	return out
}

// Links returns all links, autolinks, and images in d.
func (d *Document) Links() []LinkInfo { return ExtractLinks(d) }

// ExtractCodeBlocks returns all code blocks in document order.
func ExtractCodeBlocks(doc *Document) []*CodeBlock {
	if doc == nil {
		return nil
	}
	var out []*CodeBlock
	WalkBlocks(doc.Blocks, func(b Block) bool {
		if c, ok := b.(*CodeBlock); ok {
			out = append(out, c)
		}
		return true
	})
	return out
}

// CodeBlocks returns all code blocks in d.
func (d *Document) CodeBlocks() []*CodeBlock { return ExtractCodeBlocks(d) }

// ExtractMath returns all display and inline TeX math expressions in document order.
func ExtractMath(doc *Document) []MathInfo {
	if doc == nil {
		return nil
	}
	var out []MathInfo
	WalkBlocks(doc.Blocks, func(b Block) bool {
		switch x := b.(type) {
		case *MathBlock:
			out = append(out, MathInfo{
				Tex:     x.Tex,
				Display: true,
				Tag:     x.Tag,
				Span:    x.Span,
			})
		case *Heading:
			collectInlineMath(x.Children, &out)
		case *Paragraph:
			collectInlineMath(x.Children, &out)
		case *Table:
			for _, c := range x.Header.Cells {
				collectInlineMath(c.Children, &out)
			}
			for _, r := range x.Rows {
				for _, c := range r.Cells {
					collectInlineMath(c.Children, &out)
				}
			}
		case *DefinitionList:
			for _, item := range x.Items {
				collectInlineMath(item.Term, &out)
			}
		}
		return true
	})
	return out
}

func collectInlineMath(inlines []Inline, out *[]MathInfo) {
	WalkInlines(inlines, func(n Inline) bool {
		if m, ok := n.(*MathInline); ok {
			*out = append(*out, MathInfo{
				Tex:     m.Tex,
				Display: false,
				Span:    m.Span,
			})
		}
		return true
	})
}

// Math returns all display and inline TeX math expressions in d.
func (d *Document) Math() []MathInfo { return ExtractMath(d) }

// TaskCount returns the total number of GFM task-list items in d.
func (d *Document) TaskCount() int {
	if d == nil {
		return 0
	}
	count := 0
	WalkBlocks(d.Blocks, func(b Block) bool {
		if li, ok := b.(*ListItem); ok && li.Task {
			count++
		}
		return true
	})
	return count
}

// BlockKey returns a stable structural 64-bit hash key for top-level block i,
// suitable for per-block UI memoization. If i is out of range, it returns 0.
func (d *Document) BlockKey(i int) uint64 {
	if d == nil || i < 0 || i >= len(d.Blocks) {
		return 0
	}
	if i < len(d.BlockHashes) && d.BlockHashes[i] != 0 {
		return d.BlockHashes[i]
	}
	return HashBlock(d.Blocks[i])
}

// HashBlock computes a deterministic FNV-1a 64-bit structural hash of b.
func HashBlock(b Block) uint64 {
	h := fnv.New64a()
	hashBlockInto(h, b)
	v := h.Sum64()
	if v == 0 {
		return 1
	}
	return v
}

func hashByte(h hash.Hash64, v byte) {
	var buf [1]byte
	buf[0] = v
	_, _ = h.Write(buf[:])
}

func hashInt(h hash.Hash64, v int) {
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], uint64(v))
	_, _ = h.Write(buf[:])
}

func hashStr(h hash.Hash64, s string) {
	hashInt(h, len(s))
	_, _ = h.Write([]byte(s))
}

func hashBlockInto(h hash.Hash64, b Block) {
	if b == nil {
		hashByte(h, 0)
		return
	}
	hashByte(h, byte(b.BlockKind()))
	switch x := b.(type) {
	case *Heading:
		hashInt(h, x.Level)
		hashStr(h, x.Slug)
		hashInlinesInto(h, x.Children)
	case *Paragraph:
		hashInlinesInto(h, x.Children)
	case *ThematicBreak:
		hashByte(h, x.Marker)
	case *CodeBlock:
		hashStr(h, x.Lang)
		hashStr(h, x.Info)
		hashStr(h, x.Code)
	case *MathBlock:
		hashStr(h, x.Tex)
		hashStr(h, x.Delimiter)
		hashStr(h, x.Tag)
	case *Blockquote:
		hashInt(h, len(x.Blocks))
		for _, child := range x.Blocks {
			hashBlockInto(h, child)
		}
	case *Callout:
		hashByte(h, byte(x.Kind))
		hashStr(h, x.Title)
		hashInt(h, len(x.Blocks))
		for _, child := range x.Blocks {
			hashBlockInto(h, child)
		}
	case *List:
		if x.Ordered {
			hashByte(h, 1)
		} else {
			hashByte(h, 0)
		}
		hashInt(h, x.Start)
		hashByte(h, x.Delimiter)
		if x.Tight {
			hashByte(h, 1)
		} else {
			hashByte(h, 0)
		}
		hashInt(h, len(x.Items))
		for _, item := range x.Items {
			hashBlockInto(h, item)
		}
	case *ListItem:
		if x.Task {
			hashByte(h, 1)
		} else {
			hashByte(h, 0)
		}
		if x.Checked {
			hashByte(h, 1)
		} else {
			hashByte(h, 0)
		}
		hashInt(h, x.TaskIndex)
		hashInt(h, len(x.Blocks))
		for _, child := range x.Blocks {
			hashBlockInto(h, child)
		}
	case *Table:
		hashInt(h, len(x.Aligns))
		for _, a := range x.Aligns {
			hashByte(h, byte(a))
		}
		hashRow := func(r TableRow) {
			hashInt(h, len(r.Cells))
			for _, c := range r.Cells {
				hashByte(h, byte(c.Align))
				hashInlinesInto(h, c.Children)
			}
		}
		hashRow(x.Header)
		hashInt(h, len(x.Rows))
		for _, r := range x.Rows {
			hashRow(r)
		}
	case *FootnoteDef:
		hashStr(h, x.Label)
		hashInt(h, x.Index)
		hashInt(h, len(x.Blocks))
		for _, child := range x.Blocks {
			hashBlockInto(h, child)
		}
	case *DefinitionList:
		hashInt(h, len(x.Items))
		for _, item := range x.Items {
			hashInlinesInto(h, item.Term)
			hashInt(h, len(item.Definitions))
			for _, def := range item.Definitions {
				hashInt(h, len(def))
				for _, blk := range def {
					hashBlockInto(h, blk)
				}
			}
		}
	case *HTMLBlock:
		hashInt(h, x.Rule)
		hashStr(h, x.Raw)
	}
}

func hashInlinesInto(h hash.Hash64, inlines []Inline) {
	hashInt(h, len(inlines))
	for _, n := range inlines {
		if n == nil {
			hashByte(h, 0)
			continue
		}
		hashByte(h, byte(n.InlineKind()))
		switch x := n.(type) {
		case *Text:
			hashStr(h, x.Value)
		case *SoftBreak, *HardBreak:
		case *CodeSpan:
			hashStr(h, x.Code)
		case *Emphasis:
			hashInlinesInto(h, x.Children)
		case *Strong:
			hashInlinesInto(h, x.Children)
		case *Strikethrough:
			hashInlinesInto(h, x.Children)
		case *Highlight:
			hashInlinesInto(h, x.Children)
		case *Link:
			hashStr(h, x.Dest)
			hashStr(h, x.Title)
			hashInlinesInto(h, x.Children)
		case *AutoLink:
			hashStr(h, x.Dest)
			hashStr(h, x.Label)
		case *Image:
			hashStr(h, x.Dest)
			hashStr(h, x.Title)
			hashStr(h, x.Alt)
		case *MathInline:
			hashStr(h, x.Tex)
			hashStr(h, x.Delimiter)
		case *FootnoteRef:
			hashStr(h, x.Label)
			hashInt(h, x.Index)
		case *HTMLInline:
			hashStr(h, x.Raw)
		}
	}
}
