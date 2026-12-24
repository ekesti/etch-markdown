package view

import (
	"net/url"
	"strings"
	"sync"

	"ekesti.dev/etch-markdown/ast"
	"ekesti.dev/etch/gfx/text"
	"ekesti.dev/etch/ui"
)

// Controller is a zero-value embeddable handle exposing imperative scroll,
// heading anchor navigation, TOC queries, selection access, and refresh
// controls for a Markdown view. Pass via Options{Controller: &ctrl}.
type Controller struct {
	mu   sync.RWMutex
	ctrl *viewCtrl
}

func (c *Controller) bind(vc *viewCtrl) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.ctrl = vc
	c.mu.Unlock()
}

func (c *Controller) get() *viewCtrl {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	vc := c.ctrl
	c.mu.RUnlock()
	return vc
}

// ScrollToSlug scrolls the Markdown view so the heading (or footnote anchor)
// matching slug is visible near the top of the viewport. Leading '#' is optional.
// Returns true if a matching anchor exists in the current document.
func (c *Controller) ScrollToSlug(slug string) bool {
	vc := c.get()
	if vc == nil {
		return false
	}
	return vc.scrollToSlug(slug)
}

// Headings returns the table of contents entries for all headings in the
// currently rendered document in document order.
func (c *Controller) Headings() []ast.TOCEntry {
	vc := c.get()
	if vc == nil {
		return nil
	}
	vc.mu.RLock()
	doc := vc.doc
	vc.mu.RUnlock()
	if doc == nil {
		return nil
	}
	return doc.TOC()
}

// ScrollY returns the current vertical scroll offset in DIPs (L1 read; zero rebuilds).
func (c *Controller) ScrollY() float32 {
	vc := c.get()
	if vc == nil || vc.scroll == nil {
		return 0
	}
	_, y := vc.scroll.Offset()
	return y
}

// SetScrollY sets the vertical scroll offset in DIPs without rebuilding scopes.
func (c *Controller) SetScrollY(y float32) {
	vc := c.get()
	if vc == nil || vc.scroll == nil {
		return
	}
	if y < 0 {
		y = 0
	}
	sx, _ := vc.scroll.Offset()
	vc.scroll.ScrollTo(sx, y)
}

// Refresh forces the bound Markdown view to re-evaluate its blocks and theme.
func (c *Controller) Refresh() {
	vc := c.get()
	if vc == nil {
		return
	}
	vc.rev.Update(func(v uint64) uint64 { return v + 1 })
}

// SelectedText returns the currently selected text inside the Markdown view,
// or "" if no text is selected.
func (c *Controller) SelectedText() string {
	vc := c.get()
	if vc == nil {
		return ""
	}
	vc.selMu.RLock()
	sel := vc.selectedText
	vc.selMu.RUnlock()
	return sel
}

// ClearSelection clears any active inline text selection without rebuilding L2 scopes.
func (c *Controller) ClearSelection() {
	vc := c.get()
	if vc == nil {
		return
	}
	vc.clearSelection(nil)
}

type selectionOwner interface {
	clearSelectionVisual()
}

type viewCtrl struct {
	mu           sync.RWMutex
	doc          *ast.Document
	opts         Options
	theme        Theme
	themeHash    uint64
	ts           *text.System
	dark         bool
	ownScroll    ui.ScrollState
	scroll       *ui.ScrollState
	contentRef   ui.Ref
	rev          ui.State[uint64]
	slugRefs     map[string]*ui.Ref
	taskState    map[int]bool // local optimistic toggle state keyed by TaskIndex
	taskDocSrc   string
	selMu        sync.RWMutex
	selOwner     selectionOwner
	selectedText string

	// Cached parse result for view.Markdown(c, src, opts).
	cachedSrc string
	cachedDoc *ast.Document
}

func (vc *viewCtrl) sync(doc *ast.Document, opts Options, ts *text.System, dark bool) {
	vc.mu.Lock()
	vc.doc = doc
	vc.opts = opts
	vc.ts = ts
	vc.dark = dark
	vc.theme = resolveTheme(opts.Theme, dark, opts.Compact)
	vc.themeHash = vc.theme.hash()
	if opts.Scroll != nil {
		vc.scroll = opts.Scroll
	} else {
		vc.scroll = &vc.ownScroll
	}
	if vc.slugRefs == nil {
		vc.slugRefs = make(map[string]*ui.Ref, 16)
	}
	if doc != nil && doc.Source != vc.taskDocSrc {
		vc.taskDocSrc = doc.Source
		if vc.taskState != nil {
			clear(vc.taskState)
		}
	}
	vc.mu.Unlock()
	if opts.Controller != nil {
		opts.Controller.bind(vc)
	}
}

func (vc *viewCtrl) anchorRef(slug string) *ui.Ref {
	key := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(slug, "#")))
	if key == "" {
		return nil
	}
	vc.mu.Lock()
	defer vc.mu.Unlock()
	if vc.slugRefs == nil {
		vc.slugRefs = make(map[string]*ui.Ref, 16)
	}
	r := vc.slugRefs[key]
	if r == nil {
		r = &ui.Ref{}
		vc.slugRefs[key] = r
	}
	return r
}

func (vc *viewCtrl) scrollToSlug(slug string) bool {
	key := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(slug, "#")))
	if key == "" {
		return false
	}
	vc.mu.RLock()
	ref := vc.slugRefs[key]
	scroll := vc.scroll
	disableScroll := vc.opts.DisableScroll
	vc.mu.RUnlock()
	if ref == nil {
		return false
	}
	if !disableScroll && scroll != nil {
		if hb, okH := ref.Bounds(); okH {
			if cb, okC := vc.contentRef.Bounds(); okC {
				targetY := max(float32(hb.Y-cb.Y)-12, 0)
				sx, _ := scroll.Offset()
				scroll.ScrollTo(sx, targetY)
				return true
			}
		}
	}
	ref.ScrollIntoView()
	return true
}

func (vc *viewCtrl) setSelection(owner selectionOwner, text string) {
	vc.selMu.Lock()
	prev := vc.selOwner
	vc.selOwner = owner
	vc.selectedText = text
	vc.selMu.Unlock()
	if prev != nil && prev != owner {
		prev.clearSelectionVisual()
	}
}

func (vc *viewCtrl) clearSelection(except selectionOwner) {
	vc.selMu.Lock()
	prev := vc.selOwner
	if prev == except {
		vc.selMu.Unlock()
		return
	}
	vc.selOwner = nil
	vc.selectedText = ""
	vc.selMu.Unlock()
	if prev != nil {
		prev.clearSelectionVisual()
	}
}

func (vc *viewCtrl) resolveURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "#") || vc.opts.BaseURL == "" {
		return raw
	}
	base, err := url.Parse(vc.opts.BaseURL)
	if err != nil {
		return raw
	}
	rel, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return base.ResolveReference(rel).String()
}

func (vc *viewCtrl) handleLinkClick(href, title string) {
	if strings.HasPrefix(href, "#") {
		if vc.opts.OnLinkClick != nil {
			vc.opts.OnLinkClick(href, title)
			return
		}
		vc.scrollToSlug(href)
		return
	}
	resolved := vc.resolveURL(href)
	if vc.opts.OnLinkClick != nil {
		vc.opts.OnLinkClick(resolved, title)
	}
}

func (vc *viewCtrl) taskChecked(idx int, defaultChecked bool) bool {
	vc.mu.RLock()
	defer vc.mu.RUnlock()
	if vc.taskState != nil {
		if v, ok := vc.taskState[idx]; ok {
			return v
		}
	}
	return defaultChecked
}

func (vc *viewCtrl) toggleTask(idx int, defaultChecked bool) bool {
	vc.mu.Lock()
	if vc.taskState == nil {
		vc.taskState = make(map[int]bool, 8)
	}
	cur := defaultChecked
	if v, ok := vc.taskState[idx]; ok {
		cur = v
	}
	next := !cur
	vc.taskState[idx] = next
	cb := vc.opts.OnCheckboxToggle
	vc.mu.Unlock()
	if cb != nil {
		cb(idx, next)
	}
	return next
}
