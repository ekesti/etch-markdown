package ast

import "strings"

// Document is the root of a parsed Markdown AST. Once produced by a parser,
// a Document and all of its reachable nodes are treated as immutable.
type Document struct {
	// Source is the normalized source text from which the document was parsed.
	Source string
	// Frontmatter holds optional leading YAML or TOML document metadata.
	Frontmatter *Frontmatter
	// Blocks are the top-level block nodes in document order.
	Blocks []Block
	// BlockHashes holds optional per-block structural hashes parallel to Blocks,
	// populated by the parser and StreamParser for O(1) memoization keys.
	BlockHashes []uint64
	// StableCount is the number of leading top-level blocks guaranteed finalized
	// during incremental streaming (equal to len(Blocks) for static Parse).
	StableCount int
	// References maps normalized lowercase link reference labels to definitions.
	References map[string]*LinkRef
	// Footnotes maps footnote labels to their definitions.
	Footnotes map[string]*FootnoteDef
	// FootnoteOrder lists footnote labels in first-reference/definition display order.
	FootnoteOrder []string
}

// FrontmatterFormat identifies the syntax of a document frontmatter block.
type FrontmatterFormat uint8

const (
	FrontmatterYAML FrontmatterFormat = iota + 1
	FrontmatterTOML
)

// String returns the format name ("yaml" or "toml").
func (f FrontmatterFormat) String() string {
	switch f {
	case FrontmatterYAML:
		return "yaml"
	case FrontmatterTOML:
		return "toml"
	default:
		return "unknown"
	}
}

// FrontmatterField is a top-level key/value pair parsed from frontmatter.
type FrontmatterField struct {
	Key   string
	Value string
}

// Frontmatter represents leading YAML (---) or TOML (+++) document metadata.
type Frontmatter struct {
	Format FrontmatterFormat
	Raw    string
	Fields []FrontmatterField
	Span   Span
}

// LinkRef is a link reference definition ([label]: dest "title").
type LinkRef struct {
	Label string
	Dest  string
	Title string
	Span  Span
}

// BlockKind enumerates the concrete Block node kinds.
type BlockKind uint8

const (
	BlockHeading BlockKind = iota + 1
	BlockParagraph
	BlockThematicBreak
	BlockCodeBlock
	BlockMathBlock
	BlockBlockquote
	BlockCallout
	BlockList
	BlockListItem
	BlockTable
	BlockFootnoteDef
	BlockDefinitionList
	BlockHTMLBlock
)

// String returns a human-readable name for k.
func (k BlockKind) String() string {
	switch k {
	case BlockHeading:
		return "Heading"
	case BlockParagraph:
		return "Paragraph"
	case BlockThematicBreak:
		return "ThematicBreak"
	case BlockCodeBlock:
		return "CodeBlock"
	case BlockMathBlock:
		return "MathBlock"
	case BlockBlockquote:
		return "Blockquote"
	case BlockCallout:
		return "Callout"
	case BlockList:
		return "List"
	case BlockListItem:
		return "ListItem"
	case BlockTable:
		return "Table"
	case BlockFootnoteDef:
		return "FootnoteDef"
	case BlockDefinitionList:
		return "DefinitionList"
	case BlockHTMLBlock:
		return "HTMLBlock"
	default:
		return "UnknownBlock"
	}
}

// Block is implemented by every block-level Markdown AST node.
type Block interface {
	blockNode()
	BlockKind() BlockKind
	SourceSpan() Span
}

// Heading represents an ATX (# ... #) or Setext (=== / ---) heading.
type Heading struct {
	Level    int // 1..6
	Slug     string
	Setext   bool
	Children []Inline
	Span     Span
}

func (*Heading) blockNode()           {}
func (*Heading) BlockKind() BlockKind { return BlockHeading }
func (h *Heading) SourceSpan() Span   { return h.Span }

// Paragraph represents a paragraph of inline content.
type Paragraph struct {
	Children []Inline
	Span     Span
}

func (*Paragraph) blockNode()           {}
func (*Paragraph) BlockKind() BlockKind { return BlockParagraph }
func (p *Paragraph) SourceSpan() Span   { return p.Span }

// ThematicBreak represents a horizontal rule (---, ***, ___).
type ThematicBreak struct {
	Marker byte // '-', '*', or '_'
	Span   Span
}

func (*ThematicBreak) blockNode()           {}
func (*ThematicBreak) BlockKind() BlockKind { return BlockThematicBreak }
func (t *ThematicBreak) SourceSpan() Span   { return t.Span }

// CodeBlock represents a fenced or indented code block.
type CodeBlock struct {
	Lang      string // First word of the info string (e.g. "go")
	Info      string // Full unescaped info string (e.g. "go title=\"main.go\"")
	Meta      string // Remainder of info string after Lang
	Code      string // Literal code text
	Fenced    bool
	FenceChar byte // '`' or '~' when Fenced
	FenceLen  int  // Opening fence length when Fenced
	Span      Span
}

func (*CodeBlock) blockNode()           {}
func (*CodeBlock) BlockKind() BlockKind { return BlockCodeBlock }
func (c *CodeBlock) SourceSpan() Span   { return c.Span }

// MathBlock represents a display math block ($$...$$ or \[...\]).
type MathBlock struct {
	Tex       string // Raw TeX source inside delimiters
	Delimiter string // "$$" or "\\["
	Tag       string // Optional equation label from \tag{...}
	Span      Span
}

func (*MathBlock) blockNode()           {}
func (*MathBlock) BlockKind() BlockKind { return BlockMathBlock }
func (m *MathBlock) SourceSpan() Span   { return m.Span }

// Blockquote represents a quoted sequence of blocks (> ...).
type Blockquote struct {
	Blocks []Block
	Span   Span
}

func (*Blockquote) blockNode()           {}
func (*Blockquote) BlockKind() BlockKind { return BlockBlockquote }
func (b *Blockquote) SourceSpan() Span   { return b.Span }

// CalloutKind identifies a GitHub-style alert/callout block.
type CalloutKind uint8

const (
	CalloutNote CalloutKind = iota + 1
	CalloutTip
	CalloutImportant
	CalloutWarning
	CalloutCaution
)

// String returns the canonical uppercase callout kind name.
func (k CalloutKind) String() string {
	switch k {
	case CalloutNote:
		return "NOTE"
	case CalloutTip:
		return "TIP"
	case CalloutImportant:
		return "IMPORTANT"
	case CalloutWarning:
		return "WARNING"
	case CalloutCaution:
		return "CAUTION"
	default:
		return "NOTE"
	}
}

// ParseCalloutKind parses a case-insensitive GitHub alert keyword.
func ParseCalloutKind(s string) (CalloutKind, bool) {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "NOTE":
		return CalloutNote, true
	case "TIP":
		return CalloutTip, true
	case "IMPORTANT":
		return CalloutImportant, true
	case "WARNING":
		return CalloutWarning, true
	case "CAUTION":
		return CalloutCaution, true
	default:
		return 0, false
	}
}

// Callout represents a GitHub-style alert blockquote (> [!NOTE] ...).
type Callout struct {
	Kind   CalloutKind
	Title  string // Optional custom title; empty means default title for Kind
	Blocks []Block
	Span   Span
}

func (*Callout) blockNode()           {}
func (*Callout) BlockKind() BlockKind { return BlockCallout }
func (c *Callout) SourceSpan() Span   { return c.Span }

// List represents an ordered, unordered, or task list.
type List struct {
	Ordered   bool
	Start     int  // Starting number for ordered lists (default 1)
	Delimiter byte // '.', ')' for ordered; '-', '+', '*' for unordered
	Tight     bool
	Items     []*ListItem
	Span      Span
}

func (*List) blockNode()           {}
func (*List) BlockKind() BlockKind { return BlockList }
func (l *List) SourceSpan() Span   { return l.Span }

// ListItem represents a single entry inside a List.
type ListItem struct {
	Task      bool // True if the item begins with a GFM task checkbox [ ] / [x]
	Checked   bool // Checkbox state when Task is true
	TaskIndex int  // 0-based document-wide task index when Task is true; -1 otherwise
	Blocks    []Block
	Span      Span
}

func (*ListItem) blockNode()           {}
func (*ListItem) BlockKind() BlockKind { return BlockListItem }
func (i *ListItem) SourceSpan() Span   { return i.Span }

// Alignment specifies horizontal alignment for a GFM table column or cell.
type Alignment uint8

const (
	AlignNone Alignment = iota
	AlignLeft
	AlignCenter
	AlignRight
)

// String returns the alignment name.
func (a Alignment) String() string {
	switch a {
	case AlignLeft:
		return "left"
	case AlignCenter:
		return "center"
	case AlignRight:
		return "right"
	default:
		return "none"
	}
}

// TableCell is a single cell inside a TableRow.
type TableCell struct {
	Children []Inline
	Align    Alignment
	Span     Span
}

// TableRow is a header or body row inside a Table.
type TableRow struct {
	Cells []TableCell
	Span  Span
}

// Table represents a GitHub Flavored Markdown pipe table.
type Table struct {
	Aligns []Alignment
	Header TableRow
	Rows   []TableRow
	Span   Span
}

func (*Table) blockNode()           {}
func (*Table) BlockKind() BlockKind { return BlockTable }
func (t *Table) SourceSpan() Span   { return t.Span }

// FootnoteDef represents a footnote definition ([^label]: ...).
type FootnoteDef struct {
	Label  string
	Index  int // 1-based display index assigned by the parser
	Blocks []Block
	Span   Span
}

func (*FootnoteDef) blockNode()           {}
func (*FootnoteDef) BlockKind() BlockKind { return BlockFootnoteDef }
func (f *FootnoteDef) SourceSpan() Span   { return f.Span }

// DefinitionItem pairs a term with one or more block definitions.
type DefinitionItem struct {
	Term        []Inline
	Definitions [][]Block
	Span        Span
}

// DefinitionList represents a PHP Markdown Extra / Pandoc definition list.
type DefinitionList struct {
	Items []DefinitionItem
	Span  Span
}

func (*DefinitionList) blockNode()           {}
func (*DefinitionList) BlockKind() BlockKind { return BlockDefinitionList }
func (d *DefinitionList) SourceSpan() Span   { return d.Span }

// HTMLBlock represents a CommonMark raw HTML block (rules 1..7).
type HTMLBlock struct {
	Raw  string
	Rule int // 1..7 per CommonMark HTML block conditions
	Span Span
}

func (*HTMLBlock) blockNode()           {}
func (*HTMLBlock) BlockKind() BlockKind { return BlockHTMLBlock }
func (h *HTMLBlock) SourceSpan() Span   { return h.Span }

// InlineKind enumerates the concrete Inline node kinds.
type InlineKind uint8

const (
	InlineText InlineKind = iota + 1
	InlineSoftBreak
	InlineHardBreak
	InlineCodeSpan
	InlineEmphasis
	InlineStrong
	InlineStrikethrough
	InlineHighlight
	InlineLink
	InlineAutoLink
	InlineImage
	InlineMath
	InlineFootnoteRef
	InlineHTML
)

// String returns a human-readable name for k.
func (k InlineKind) String() string {
	switch k {
	case InlineText:
		return "Text"
	case InlineSoftBreak:
		return "SoftBreak"
	case InlineHardBreak:
		return "HardBreak"
	case InlineCodeSpan:
		return "CodeSpan"
	case InlineEmphasis:
		return "Emphasis"
	case InlineStrong:
		return "Strong"
	case InlineStrikethrough:
		return "Strikethrough"
	case InlineHighlight:
		return "Highlight"
	case InlineLink:
		return "Link"
	case InlineAutoLink:
		return "AutoLink"
	case InlineImage:
		return "Image"
	case InlineMath:
		return "MathInline"
	case InlineFootnoteRef:
		return "FootnoteRef"
	case InlineHTML:
		return "HTMLInline"
	default:
		return "UnknownInline"
	}
}

// Inline is implemented by every inline-level Markdown AST node.
type Inline interface {
	inlineNode()
	InlineKind() InlineKind
	SourceSpan() Span
}

// Text represents literal inline text.
type Text struct {
	Value string
	Span  Span
}

func (*Text) inlineNode()            {}
func (*Text) InlineKind() InlineKind { return InlineText }
func (t *Text) SourceSpan() Span     { return t.Span }

// SoftBreak represents a single newline inside a paragraph.
type SoftBreak struct {
	Span Span
}

func (*SoftBreak) inlineNode()            {}
func (*SoftBreak) InlineKind() InlineKind { return InlineSoftBreak }
func (s *SoftBreak) SourceSpan() Span     { return s.Span }

// HardBreak represents an explicit line break (trailing spaces or backslash + newline).
type HardBreak struct {
	Span Span
}

func (*HardBreak) inlineNode()            {}
func (*HardBreak) InlineKind() InlineKind { return InlineHardBreak }
func (h *HardBreak) SourceSpan() Span     { return h.Span }

// CodeSpan represents an inline backtick code span.
type CodeSpan struct {
	Code string
	Span Span
}

func (*CodeSpan) inlineNode()            {}
func (*CodeSpan) InlineKind() InlineKind { return InlineCodeSpan }
func (c *CodeSpan) SourceSpan() Span     { return c.Span }

// Emphasis represents emphasized inline content (*...* or _..._).
type Emphasis struct {
	Children []Inline
	Span     Span
}

func (*Emphasis) inlineNode()            {}
func (*Emphasis) InlineKind() InlineKind { return InlineEmphasis }
func (e *Emphasis) SourceSpan() Span     { return e.Span }

// Strong represents strongly emphasized inline content (**...** or __...__).
type Strong struct {
	Children []Inline
	Span     Span
}

func (*Strong) inlineNode()            {}
func (*Strong) InlineKind() InlineKind { return InlineStrong }
func (s *Strong) SourceSpan() Span     { return s.Span }

// Strikethrough represents GFM deleted text (~~...~~).
type Strikethrough struct {
	Children []Inline
	Span     Span
}

func (*Strikethrough) inlineNode()            {}
func (*Strikethrough) InlineKind() InlineKind { return InlineStrikethrough }
func (s *Strikethrough) SourceSpan() Span     { return s.Span }

// Highlight represents highlighted inline text (==...==).
type Highlight struct {
	Children []Inline
	Span     Span
}

func (*Highlight) inlineNode()            {}
func (*Highlight) InlineKind() InlineKind { return InlineHighlight }
func (h *Highlight) SourceSpan() Span     { return h.Span }

// Link represents an inline or reference hyperlink.
type Link struct {
	Dest     string
	Title    string
	RefLabel string // Non-empty when resolved via a link reference definition
	Children []Inline
	Span     Span
}

func (*Link) inlineNode()            {}
func (*Link) InlineKind() InlineKind { return InlineLink }
func (l *Link) SourceSpan() Span     { return l.Span }

// AutoLink represents a CommonMark <uri>/<email> or GFM extended autolink.
type AutoLink struct {
	Dest  string
	Label string
	Email bool
	Span  Span
}

func (*AutoLink) inlineNode()            {}
func (*AutoLink) InlineKind() InlineKind { return InlineAutoLink }
func (a *AutoLink) SourceSpan() Span     { return a.Span }

// Image represents an inline or reference image (![alt](dest "title")).
type Image struct {
	Dest     string
	Title    string
	Alt      string // Precomputed plain-text alt description
	Children []Inline
	Span     Span
}

func (*Image) inlineNode()            {}
func (*Image) InlineKind() InlineKind { return InlineImage }
func (i *Image) SourceSpan() Span     { return i.Span }

// MathInline represents inline TeX math ($...$ or \(...\)).
type MathInline struct {
	Tex       string
	Delimiter string // "$" or "\\("
	Span      Span
}

func (*MathInline) inlineNode()            {}
func (*MathInline) InlineKind() InlineKind { return InlineMath }
func (m *MathInline) SourceSpan() Span     { return m.Span }

// FootnoteRef represents an inline footnote reference ([^label]).
type FootnoteRef struct {
	Label string
	Index int // 1-based display index when resolved, or 0 if undefined
	Span  Span
}

func (*FootnoteRef) inlineNode()            {}
func (*FootnoteRef) InlineKind() InlineKind { return InlineFootnoteRef }
func (f *FootnoteRef) SourceSpan() Span     { return f.Span }

// HTMLInline represents a raw inline HTML tag, comment, or declaration.
type HTMLInline struct {
	Raw  string
	Span Span
}

func (*HTMLInline) inlineNode()            {}
func (*HTMLInline) InlineKind() InlineKind { return InlineHTML }
func (h *HTMLInline) SourceSpan() Span     { return h.Span }
