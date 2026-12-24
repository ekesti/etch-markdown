package parser

import (
	"strings"
	"sync"

	"ekesti.dev/etch-markdown/ast"
)

// StreamParser incrementally parses Markdown chunks as they arrive (for example,
// token-by-token AI chat streaming) while keeping completed leading top-level
// blocks pointer-identical and hash-stable across updates.
//
// StreamParser is safe for concurrent read/write use.
type StreamParser struct {
	mu   sync.Mutex
	opts Options

	buf               strings.Builder
	pendingCR         bool
	norm              string // full normalized source accumulated so far
	frontmatter       *ast.Frontmatter
	fmResolved        bool
	stableOffset      int // byte offset in norm where active tail begins
	stableBlocks      []ast.Block
	stableHashes      []uint64
	stableTasks       int
	committedHeadings []string

	refs          map[string]*ast.LinkRef
	footnotes     map[string]*ast.FootnoteDef
	footnoteOrder []string

	doc *ast.Document
}

// NewStreamParser creates a new incremental StreamParser. If no Options are
// provided, DefaultOptions() is used.
func NewStreamParser(opts ...Options) *StreamParser {
	o := DefaultOptions()
	if len(opts) > 0 {
		o = opts[0]
	}
	return &StreamParser{
		opts:      o,
		refs:      make(map[string]*ast.LinkRef),
		footnotes: make(map[string]*ast.FootnoteDef),
		doc:       &ast.Document{},
	}
}

// Write appends chunk to the stream, incrementally updates the active tail,
// commits newly finalized leading blocks, and returns the updated immutable Document.
func (s *StreamParser) Write(chunk string) *ast.Document {
	s.mu.Lock()
	defer s.mu.Unlock()

	if chunk == "" {
		return s.doc
	}
	appendNormalizedChunk(&s.buf, chunk, &s.pendingCR)
	s.norm = s.buf.String()
	return s.reparseLocked(false)
}

// Finish marks the stream complete so all remaining tail blocks become stable
// and returns the final immutable Document.
func (s *StreamParser) Finish() *ast.Document {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.reparseLocked(true)
}

// Document returns the most recently parsed immutable Document snapshot.
func (s *StreamParser) Document() *ast.Document {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.doc
}

// Source returns the normalized Markdown source accumulated so far.
func (s *StreamParser) Source() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.norm
}

// StableBlockCount returns the number of leading top-level blocks that are
// finalized and guaranteed not to change on future Write calls (unless a late
// reference or footnote definition invalidates earlier references).
func (s *StreamParser) StableBlockCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.stableBlocks)
}

// Reset clears all accumulated input and parser state.
func (s *StreamParser) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.buf.Reset()
	s.pendingCR = false
	s.norm = ""
	s.frontmatter = nil
	s.fmResolved = false
	s.stableOffset = 0
	s.stableBlocks = nil
	s.stableHashes = nil
	s.stableTasks = 0
	s.committedHeadings = nil
	s.refs = make(map[string]*ast.LinkRef)
	s.footnotes = make(map[string]*ast.FootnoteDef)
	s.footnoteOrder = nil
	s.doc = &ast.Document{}
}

func (s *StreamParser) reparseLocked(finishing bool) *ast.Document {
	if s.norm == "" {
		s.doc = &ast.Document{}
		return s.doc
	}

	// Resolve frontmatter before committing any blocks.
	if s.opts.Frontmatter && !s.fmResolved && s.stableOffset == 0 {
		if fm, endOff := parseFrontmatter(s.norm); fm != nil {
			s.frontmatter = fm
			s.fmResolved = true
			s.stableOffset = endOff
		} else if !couldBeIncompleteFrontmatter(s.norm) || finishing {
			s.fmResolved = true
		}
	}

	// Parse only the active tail starting at s.stableOffset using a fresh Slugger
	// primed with committed heading titles so duplicate slugs match static Parse.
	tailSlugger := ast.NewSlugger()
	for _, title := range s.committedHeadings {
		tailSlugger.Slug(title)
	}
	tailDoc := parseDocumentTail(
		s.norm,
		s.opts,
		tailSlugger,
		s.stableOffset,
		s.stableTasks,
		s.refs,
		s.footnotes,
		s.footnoteOrder,
	)

	// If the tail introduced a new LinkRef or FootnoteDef and we already had
	// committed stable blocks, re-parse from scratch once so earlier references resolve.
	if len(s.stableBlocks) > 0 && (len(tailDoc.References) > len(s.refs) || len(tailDoc.Footnotes) > len(s.footnotes)) {
		full := ParseWithOptions(s.norm, s.opts)
		s.frontmatter = full.Frontmatter
		s.fmResolved = true
		s.refs = copyRefs(full.References)
		s.footnotes = copyFootnotes(full.Footnotes)
		s.footnoteOrder = append([]string(nil), full.FootnoteOrder...)
		s.stableBlocks = nil
		s.stableHashes = nil
		s.stableOffset = 0
		if full.Frontmatter != nil {
			s.stableOffset = full.Frontmatter.Span.End
		}
		s.stableTasks = 0
		s.committedHeadings = nil
		commitN := countCommittableBlocks(s.norm, full.Blocks, s.opts, finishing)
		s.commitBlocksLocked(full.Blocks[:commitN], full.BlockHashes[:commitN])
		full.StableCount = len(s.stableBlocks)
		s.doc = full
		return s.doc
	}

	// Only commit blocks once frontmatter resolution is settled.
	commitN := 0
	if !s.opts.Frontmatter || s.fmResolved {
		commitN = countCommittableBlocks(s.norm, tailDoc.Blocks, s.opts, finishing)
	}
	if commitN > 0 {
		s.commitBlocksLocked(tailDoc.Blocks[:commitN], tailDoc.BlockHashes[:commitN])
	}

	// Assemble immutable Document snapshot combining stable prefix + active tail.
	tailRem := tailDoc.Blocks[commitN:]
	tailRemHashes := tailDoc.BlockHashes[commitN:]
	total := len(s.stableBlocks) + len(tailRem)

	blocks := make([]ast.Block, total)
	copy(blocks, s.stableBlocks)
	copy(blocks[len(s.stableBlocks):], tailRem)

	hashes := make([]uint64, total)
	copy(hashes, s.stableHashes)
	copy(hashes[len(s.stableHashes):], tailRemHashes)

	if len(tailDoc.References) > 0 {
		s.refs = copyRefs(tailDoc.References)
	}
	if len(tailDoc.Footnotes) > 0 {
		s.footnotes = copyFootnotes(tailDoc.Footnotes)
		s.footnoteOrder = append([]string(nil), tailDoc.FootnoteOrder...)
	}

	doc := &ast.Document{
		Source:        s.norm,
		Frontmatter:   s.frontmatter,
		Blocks:        blocks,
		BlockHashes:   hashes,
		StableCount:   len(s.stableBlocks),
		References:    copyRefs(s.refs),
		Footnotes:     copyFootnotes(s.footnotes),
		FootnoteOrder: append([]string(nil), s.footnoteOrder...),
	}
	s.doc = doc
	return doc
}

func (s *StreamParser) commitBlocksLocked(blocks []ast.Block, hashes []uint64) {
	for i, b := range blocks {
		s.stableBlocks = append(s.stableBlocks, b)
		s.stableHashes = append(s.stableHashes, hashes[i])
		sp := b.SourceSpan()
		if sp.End > s.stableOffset {
			s.stableOffset = sp.End
		}
		ast.WalkBlocks([]ast.Block{b}, func(node ast.Block) bool {
			switch x := node.(type) {
			case *ast.Heading:
				s.committedHeadings = append(s.committedHeadings, ast.PlainText(x.Children))
			case *ast.ListItem:
				if x.Task {
					s.stableTasks++
				}
			}
			return true
		})
	}
}

// countCommittableBlocks returns how many leading blocks in tailBlocks are
// guaranteed finalized and cannot be altered by future appended chunks.
func countCommittableBlocks(norm string, tailBlocks []ast.Block, opts Options, finishing bool) int {
	n := len(tailBlocks)
	if n == 0 {
		return 0
	}
	if finishing {
		return n
	}

	commit := 0
	if n >= 2 {
		commit = n - 1
		if opts.DefinitionLists {
			last := tailBlocks[n-1]
			if _, prevIsPara := tailBlocks[n-2].(*ast.Paragraph); prevIsPara {
				lastRaw := strings.TrimSpace(last.SourceSpan().Slice(norm))
				if lastRaw == ":" {
					commit = n - 2
				}
			}
		}
	}

	// A single self-contained closed block followed by "\n\n" can commit immediately.
	if commit == n-1 && n >= 1 {
		last := tailBlocks[n-1]
		sp := last.SourceSpan()
		if sp.End <= len(norm) && strings.HasSuffix(norm, "\n\n") && canCommitAfterBlankLine(last, norm, opts) {
			commit = n
		}
	}
	return commit
}

func canCommitAfterBlankLine(b ast.Block, norm string, opts Options) bool {
	switch x := b.(type) {
	case *ast.Heading, *ast.ThematicBreak:
		return true
	case *ast.CodeBlock:
		if !x.Fenced {
			return false
		}
		raw := strings.TrimRight(x.Span.Slice(norm), "\n")
		nl := strings.LastIndexByte(raw, '\n')
		if nl < 0 {
			return false
		}
		return isFenceClose(raw[nl+1:], x.FenceChar, x.FenceLen)
	case *ast.MathBlock:
		raw := strings.TrimSpace(x.Span.Slice(norm))
		if x.Delimiter == "$$" {
			return strings.HasSuffix(raw, "$$") && len(raw) > 2
		}
		if x.Delimiter == `\[` {
			return strings.HasSuffix(raw, `\]`) && len(raw) > 2
		}
		return false
	case *ast.Paragraph:
		return !opts.DefinitionLists
	default:
		return false
	}
}

func couldBeIncompleteFrontmatter(norm string) bool {
	if norm == "-" || norm == "--" || norm == "---" ||
		norm == "+" || norm == "++" || norm == "+++" {
		return true
	}
	return strings.HasPrefix(norm, "---\n") || strings.HasPrefix(norm, "+++\n")
}

func parseDocumentTail(
	src string,
	opts Options,
	slugger *ast.Slugger,
	baseOffset int,
	startTaskIdx int,
	existingRefs map[string]*ast.LinkRef,
	existingFootnotes map[string]*ast.FootnoteDef,
	existingFootnoteOrder []string,
) *ast.Document {
	lines := splitSrcLines(src, baseOffset)
	st := &blockParserState{
		opts:          opts,
		refs:          copyRefs(existingRefs),
		footnotes:     copyFootnotes(existingFootnotes),
		footnoteOrder: append([]string(nil), existingFootnoteOrder...),
		footnoteSeen:  make(map[string]int, len(existingFootnoteOrder)),
		slugger:       slugger,
		taskCounter:   startTaskIdx,
	}
	if st.refs == nil {
		st.refs = make(map[string]*ast.LinkRef)
	}
	if st.footnotes == nil {
		st.footnotes = make(map[string]*ast.FootnoteDef)
	}
	for i, lbl := range st.footnoteOrder {
		st.footnoteSeen[lbl] = i + 1
	}

	blocks := st.parseBlocks(lines, 0)
	st.resolveInlines(blocks)

	for _, label := range st.footnoteDefs {
		if fn := st.footnotes[label]; fn != nil {
			if _, ok := st.footnoteSeen[label]; !ok {
				st.footnoteOrder = append(st.footnoteOrder, label)
				st.footnoteSeen[label] = len(st.footnoteOrder)
				fn.Index = st.footnoteSeen[label]
			}
		}
	}

	ast.WalkBlocks(blocks, func(b ast.Block) bool {
		switch x := b.(type) {
		case *ast.Heading:
			x.Slug = st.slugger.Slug(ast.PlainText(x.Children))
		case *ast.ListItem:
			if x.Task {
				x.TaskIndex = st.taskCounter
				st.taskCounter++
			}
		}
		return true
	})

	hashes := make([]uint64, len(blocks))
	for i, b := range blocks {
		hashes[i] = ast.HashBlock(b)
	}
	return &ast.Document{
		Source:        src,
		Blocks:        blocks,
		BlockHashes:   hashes,
		References:    st.refs,
		Footnotes:     st.footnotes,
		FootnoteOrder: st.footnoteOrder,
	}
}

// appendNormalizedChunk incrementally normalizes CRLF, CR, and NUL bytes in
// chunk into buf in O(len(chunk)) time while preserving exact byte offsets even
// when a "\r\n" sequence is split across consecutive chunks.
func appendNormalizedChunk(buf *strings.Builder, chunk string, pendingCR *bool) {
	if chunk == "" {
		return
	}
	if *pendingCR {
		*pendingCR = false
		if chunk[0] == '\n' {
			chunk = chunk[1:]
			if chunk == "" {
				return
			}
		}
	}
	if !strings.ContainsAny(chunk, "\r\x00") {
		buf.WriteString(chunk)
		return
	}
	for i := 0; i < len(chunk); i++ {
		switch chunk[i] {
		case '\r':
			buf.WriteByte('\n')
			if i+1 < len(chunk) {
				if chunk[i+1] == '\n' {
					i++
				}
			} else {
				*pendingCR = true
			}
		case 0:
			buf.WriteRune('\uFFFD')
		default:
			buf.WriteByte(chunk[i])
		}
	}
}

func copyRefs(m map[string]*ast.LinkRef) map[string]*ast.LinkRef {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]*ast.LinkRef, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func copyFootnotes(m map[string]*ast.FootnoteDef) map[string]*ast.FootnoteDef {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]*ast.FootnoteDef, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
