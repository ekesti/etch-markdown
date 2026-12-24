package math

import (
	"container/list"
	"math"
	"sync"

	"github.com/caelyreth/untie"
)

const (
	// DefaultCacheCapacity is the default LRU entry capacity for an Engine.
	DefaultCacheCapacity = 256
	// MaxCacheCapacity clamps excessively large cache capacities.
	MaxCacheCapacity = 4096
)

// CacheStats reports bounded LRU cache utilization and hit/miss counters.
type CacheStats struct {
	Entries   int
	Capacity  int
	Hits      int64
	Misses    int64
	Evictions int64
}

type cacheKey struct {
	source          string
	dialect         Dialect
	mode            Mode
	fontSizeBits    uint32
	maxWidthBits    uint32
	align           Align
	colorPolicy     untie.ColorPolicy
	pixelGrid       untie.PixelGrid
	generateAlt     bool
	includeOverflow bool
}

func makeCacheKey(source string, dialect Dialect, mode Mode, style LayoutStyle, fontSize float32) cacheKey {
	maxWidth := style.MaxWidth
	if !isPositiveFinite(maxWidth) || mode != ModeDisplay {
		maxWidth = 0
	}
	align := style.Align
	if mode != ModeDisplay || maxWidth == 0 {
		align = AlignStart
	}
	return cacheKey{
		source:          source,
		dialect:         dialect,
		mode:            mode,
		fontSizeBits:    math.Float32bits(fontSize),
		maxWidthBits:    math.Float32bits(maxWidth),
		align:           align,
		colorPolicy:     style.ColorPolicy,
		pixelGrid:       style.PixelGrid,
		generateAlt:     style.GenerateAlt,
		includeOverflow: style.IncludeOverflow,
	}
}

type lruEntry struct {
	key   cacheKey
	value *Compiled
	elem  *list.Element
}

type compiledCache struct {
	mu        sync.Mutex
	capacity  int
	order     list.List
	entries   map[cacheKey]*lruEntry
	hits      int64
	misses    int64
	evictions int64
}

func newCompiledCache(capacity int) *compiledCache {
	if capacity <= 0 {
		return nil
	}
	if capacity > MaxCacheCapacity {
		capacity = MaxCacheCapacity
	}
	return &compiledCache{
		capacity: capacity,
		entries:  make(map[cacheKey]*lruEntry, min(capacity, 64)),
	}
}

func (c *compiledCache) get(key cacheKey) (*Compiled, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	ent, ok := c.entries[key]
	if !ok {
		c.misses++
		return nil, false
	}
	c.hits++
	c.order.MoveToFront(ent.elem)
	return ent.value, true
}

func (c *compiledCache) put(key cacheKey, value *Compiled) {
	if c == nil || value == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if ent, ok := c.entries[key]; ok {
		ent.value = value
		c.order.MoveToFront(ent.elem)
		return
	}
	ent := &lruEntry{key: key, value: value}
	ent.elem = c.order.PushFront(ent)
	c.entries[key] = ent
	for len(c.entries) > c.capacity {
		oldest := c.order.Back()
		if oldest == nil {
			break
		}
		ev := oldest.Value.(*lruEntry)
		c.order.Remove(oldest)
		delete(c.entries, ev.key)
		c.evictions++
	}
}

func (c *compiledCache) clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.entries)
	c.order.Init()
}

func (c *compiledCache) stats() CacheStats {
	if c == nil {
		return CacheStats{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return CacheStats{
		Entries:   len(c.entries),
		Capacity:  c.capacity,
		Hits:      c.hits,
		Misses:    c.misses,
		Evictions: c.evictions,
	}
}
