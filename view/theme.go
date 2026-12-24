package view

import (
	"encoding/binary"
	"hash/fnv"
	"math"
	"strconv"
	"strings"

	"ekesti.dev/etch-markdown/ast"
	"ekesti.dev/etch/ui"
	"ekesti.dev/limn"
	limntheme "ekesti.dev/limn/theme"
)

// Slug converts heading text into a GitHub-compatible anchor slug.
func Slug(s string) string {
	return ast.Slug(s)
}

// Theme configures typography, spacing, colors, and Limn syntax token colors
// for Markdown rendering. Any zero field inherits adaptive defaults for the
// active Etch light/dark appearance (c.Env().Dark).
type Theme struct {
	// Typography & spacing.
	FontFamily       string
	CodeFontFamily   string
	FontSize         float32    // Base prose font size in DIPs (default 14.5; 12 in Compact mode)
	LineHeight       float32    // Line height multiplier (default 1.58; 1.45 in Compact mode)
	CodeSize         float32    // Code font size ratio relative to FontSize (<= 2) or DIPs (> 2); default 0.9
	CodeLineHeight   float32    // Code line height multiplier (default 1.48)
	CodeBlockPadding float32    // Code block padding in ems (<= 2) or DIPs (> 2); default 12dp
	BlockSpacing     float32    // Vertical gap between blocks in ems (<= 3) or DIPs (> 3); default 0.85em
	ItemSpacing      float32    // Vertical gap between list items in ems (<= 3) or DIPs (> 3); default 0.35em
	HeadingScales    [6]float32 // H1..H6 scale factors relative to FontSize

	// Core palette.
	Background ui.Color
	Foreground ui.Color
	Heading    ui.Color
	Muted      ui.Color
	Link       ui.Color
	LinkHover  ui.Color
	Rule       ui.Color
	Border     ui.Color
	Surface    ui.Color
	Selection  ui.Color

	// Code & highlight palette.
	CodeBackground   ui.Color
	CodeForeground   ui.Color
	CodeHeaderBg     ui.Color
	CodeBorder       ui.Color
	InlineCodeBg     ui.Color
	InlineCodeFg     ui.Color
	InlineCodeBorder ui.Color
	HighlightBg      ui.Color
	HighlightFg      ui.Color

	// Blockquotes, tables, checkboxes, math.
	QuoteBar          ui.Color
	QuoteFg           ui.Color
	QuoteBg           ui.Color
	TableHeaderBg     ui.Color
	TableStripeBg     ui.Color
	TableBorder       ui.Color
	CheckboxBg        ui.Color
	CheckboxBorder    ui.Color
	CheckboxCheckedBg ui.Color
	CheckboxCheckFg   ui.Color
	MathInk           ui.Color
	MathError         ui.Color
	MathBg            ui.Color

	// Semantic GitHub Alert / Callout accents.
	CalloutNote      ui.Color
	CalloutTip       ui.Color
	CalloutImportant ui.Color
	CalloutWarning   ui.Color
	CalloutCaution   ui.Color

	// Syntax token palette indexed directly by limn.TokenKind (O(1), zero map lookups).
	Tokens [limn.KindCount]ui.Color
}

// DefaultTheme returns the adaptive dark or light Markdown theme.
func DefaultTheme(dark bool) Theme {
	if dark {
		return DefaultDarkTheme()
	}
	return DefaultLightTheme()
}

// DefaultDarkTheme returns a refined dark Markdown palette aligned with Limn tokens.
func DefaultDarkTheme() Theme {
	var toks [limn.KindCount]ui.Color
	toks[limn.Plain] = ui.Hex(0xE2E6EF)
	toks[limn.Keyword] = ui.Hex(0xC678DD)
	toks[limn.Type] = ui.Hex(0xE5C07B)
	toks[limn.Constant] = ui.Hex(0xD19A66)
	toks[limn.Number] = ui.Hex(0xD19A66)
	toks[limn.String] = ui.Hex(0x98C379)
	toks[limn.Escape] = ui.Hex(0x56B6C2)
	toks[limn.Comment] = ui.Hex(0x747E91)
	toks[limn.Func] = ui.Hex(0x61AFEF)
	toks[limn.Variable] = ui.Hex(0xE2E6EF)
	toks[limn.Property] = ui.Hex(0xE06C75)
	toks[limn.Operator] = ui.Hex(0x56B6C2)
	toks[limn.Punctuation] = ui.Hex(0xABB2BF)
	toks[limn.Section] = ui.Hex(0x61AFEF)
	toks[limn.Inserted] = ui.Hex(0x98C379)
	toks[limn.Deleted] = ui.Hex(0xF07178)
	toks[limn.Error] = ui.Hex(0xF07178)

	return Theme{
		FontFamily:        "system-ui",
		CodeFontFamily:    "monospace",
		FontSize:          14.5,
		LineHeight:        1.58,
		CodeSize:          0.88,
		CodeLineHeight:    1.48,
		CodeBlockPadding:  12,
		BlockSpacing:      0.85,
		ItemSpacing:       0.32,
		HeadingScales:     [6]float32{1.85, 1.48, 1.24, 1.08, 0.98, 0.90},
		Background:        ui.Hex(0x14171D),
		Foreground:        ui.Hex(0xE3E8F1),
		Heading:           ui.Hex(0xF4F7FC),
		Muted:             ui.Hex(0x8D97A8),
		Link:              ui.Hex(0x6CB6FF),
		LinkHover:         ui.Hex(0x96CCFF),
		Rule:              ui.RGBA(1, 1, 1, 0.11),
		Border:            ui.RGBA(1, 1, 1, 0.11),
		Surface:           ui.Hex(0x1B2029),
		Selection:         ui.RGBA(0.32, 0.58, 0.98, 0.32),
		CodeBackground:    ui.Hex(0x191D26),
		CodeForeground:    ui.Hex(0xE2E6EF),
		CodeHeaderBg:      ui.Hex(0x212632),
		CodeBorder:        ui.RGBA(1, 1, 1, 0.10),
		InlineCodeBg:      ui.RGBA(1, 1, 1, 0.08),
		InlineCodeFg:      ui.Hex(0xF0B27A),
		InlineCodeBorder:  ui.RGBA(1, 1, 1, 0.10),
		HighlightBg:       ui.RGBA(0.96, 0.78, 0.24, 0.26),
		HighlightFg:       ui.Hex(0xFBE9A6),
		QuoteBar:          ui.Hex(0x4C5C78),
		QuoteFg:           ui.Hex(0xAEB8C9),
		QuoteBg:           ui.RGBA(1, 1, 1, 0.025),
		TableHeaderBg:     ui.Hex(0x1E2430),
		TableStripeBg:     ui.RGBA(1, 1, 1, 0.024),
		TableBorder:       ui.RGBA(1, 1, 1, 0.11),
		CheckboxBg:        ui.Hex(0x1E232E),
		CheckboxBorder:    ui.RGBA(1, 1, 1, 0.28),
		CheckboxCheckedBg: ui.Hex(0x3B82F6),
		CheckboxCheckFg:   ui.Hex(0xFFFFFF),
		MathInk:           ui.Hex(0xEEF2FA),
		MathError:         ui.Hex(0xF87171),
		MathBg:            ui.RGBA(1, 1, 1, 0.03),
		CalloutNote:       ui.Hex(0x58A6FF),
		CalloutTip:        ui.Hex(0x3FB950),
		CalloutImportant:  ui.Hex(0xA371F7),
		CalloutWarning:    ui.Hex(0xD29922),
		CalloutCaution:    ui.Hex(0xF85149),
		Tokens:            toks,
	}
}

// DefaultLightTheme returns a clean light Markdown palette aligned with Limn tokens.
func DefaultLightTheme() Theme {
	var toks [limn.KindCount]ui.Color
	toks[limn.Plain] = ui.Hex(0x1F2328)
	toks[limn.Keyword] = ui.Hex(0xCF222E)
	toks[limn.Type] = ui.Hex(0x953800)
	toks[limn.Constant] = ui.Hex(0x0550AE)
	toks[limn.Number] = ui.Hex(0x0550AE)
	toks[limn.String] = ui.Hex(0x0A3069)
	toks[limn.Escape] = ui.Hex(0x0550AE)
	toks[limn.Comment] = ui.Hex(0x6E7781)
	toks[limn.Func] = ui.Hex(0x8250DF)
	toks[limn.Variable] = ui.Hex(0x1F2328)
	toks[limn.Property] = ui.Hex(0x953800)
	toks[limn.Operator] = ui.Hex(0x0550AE)
	toks[limn.Punctuation] = ui.Hex(0x24292F)
	toks[limn.Section] = ui.Hex(0x0550AE)
	toks[limn.Inserted] = ui.Hex(0x116329)
	toks[limn.Deleted] = ui.Hex(0xCF222E)
	toks[limn.Error] = ui.Hex(0xCF222E)

	return Theme{
		FontFamily:        "system-ui",
		CodeFontFamily:    "monospace",
		FontSize:          14.5,
		LineHeight:        1.58,
		CodeSize:          0.88,
		CodeLineHeight:    1.48,
		CodeBlockPadding:  12,
		BlockSpacing:      0.85,
		ItemSpacing:       0.32,
		HeadingScales:     [6]float32{1.85, 1.48, 1.24, 1.08, 0.98, 0.90},
		Background:        ui.Hex(0xFFFFFF),
		Foreground:        ui.Hex(0x1F2328),
		Heading:           ui.Hex(0x0D1117),
		Muted:             ui.Hex(0x59636E),
		Link:              ui.Hex(0x0969DA),
		LinkHover:         ui.Hex(0x0550AE),
		Rule:              ui.RGBA(0, 0, 0, 0.11),
		Border:            ui.RGBA(0, 0, 0, 0.11),
		Surface:           ui.Hex(0xF6F8FA),
		Selection:         ui.RGBA(0.09, 0.45, 0.90, 0.22),
		CodeBackground:    ui.Hex(0xF6F8FA),
		CodeForeground:    ui.Hex(0x1F2328),
		CodeHeaderBg:      ui.Hex(0xECEFF4),
		CodeBorder:        ui.RGBA(0, 0, 0, 0.10),
		InlineCodeBg:      ui.RGBA(0.09, 0.13, 0.18, 0.065),
		InlineCodeFg:      ui.Hex(0xB42318),
		InlineCodeBorder:  ui.RGBA(0, 0, 0, 0.08),
		HighlightBg:       ui.RGBA(0.99, 0.86, 0.30, 0.46),
		HighlightFg:       ui.Hex(0x1F2328),
		QuoteBar:          ui.Hex(0xB8C2CC),
		QuoteFg:           ui.Hex(0x4B5563),
		QuoteBg:           ui.RGBA(0, 0, 0, 0.02),
		TableHeaderBg:     ui.Hex(0xF2F5F8),
		TableStripeBg:     ui.RGBA(0, 0, 0, 0.022),
		TableBorder:       ui.RGBA(0, 0, 0, 0.11),
		CheckboxBg:        ui.Hex(0xFFFFFF),
		CheckboxBorder:    ui.RGBA(0, 0, 0, 0.28),
		CheckboxCheckedBg: ui.Hex(0x0969DA),
		CheckboxCheckFg:   ui.Hex(0xFFFFFF),
		MathInk:           ui.Hex(0x161B22),
		MathError:         ui.Hex(0xCF222E),
		MathBg:            ui.RGBA(0, 0, 0, 0.024),
		CalloutNote:       ui.Hex(0x0969DA),
		CalloutTip:        ui.Hex(0x1A7F37),
		CalloutImportant:  ui.Hex(0x8250DF),
		CalloutWarning:    ui.Hex(0x9A6700),
		CalloutCaution:    ui.Hex(0xCF222E),
		Tokens:            toks,
	}
}

// ThemeFromLimn derives a complete Markdown Theme from any ekesti.dev/limn/theme.Theme
// (e.g. TokyoNight, CatppuccinMocha, GithubDark, GithubLight, Dracula, OneDark),
// pairing Limn's syntax palette with harmonious document chrome.
func ThemeFromLimn(lt limntheme.Theme) Theme {
	base := DefaultDarkTheme()
	if lt.Scheme == limntheme.SchemeLight {
		base = DefaultLightTheme()
	}
	if c, ok := parseHexColor(lt.Bg); ok {
		base.Background = c
		base.CodeBackground = c
		base.Surface = c
	}
	if c, ok := parseHexColor(lt.Fg); ok {
		base.Foreground = c
		base.CodeForeground = c
		base.Heading = c
		base.MathInk = c
	}
	if c, ok := parseHexColor(lt.Numbers); ok {
		base.Muted = c
	}
	for k := limn.TokenKind(0); k < limn.TokenKind(limn.KindCount); k++ {
		if c, ok := parseHexColor(lt.Tokens[k]); ok {
			base.Tokens[k] = c
		}
	}
	if !base.Tokens[limn.Func].IsZero() {
		base.Link = base.Tokens[limn.Func]
		base.LinkHover = base.Tokens[limn.Func]
		base.CalloutNote = base.Tokens[limn.Func]
	}
	if !base.Tokens[limn.String].IsZero() {
		base.CalloutTip = base.Tokens[limn.String]
	}
	if !base.Tokens[limn.Keyword].IsZero() {
		base.CalloutImportant = base.Tokens[limn.Keyword]
	}
	if !base.Tokens[limn.Type].IsZero() {
		base.CalloutWarning = base.Tokens[limn.Type]
	}
	if !base.Tokens[limn.Error].IsZero() {
		base.CalloutCaution = base.Tokens[limn.Error]
		base.MathError = base.Tokens[limn.Error]
	}
	return base
}

func resolveTheme(override Theme, dark bool, compact bool) Theme {
	base := DefaultTheme(dark)
	if compact {
		base.FontSize = 12.5
		base.LineHeight = 1.45
		base.CodeSize = 0.92
		base.CodeLineHeight = 1.40
		base.CodeBlockPadding = 8
		base.BlockSpacing = 0.55
		base.ItemSpacing = 0.22
		base.HeadingScales = [6]float32{1.35, 1.22, 1.12, 1.04, 1.0, 0.94}
	}

	if override.FontFamily != "" {
		base.FontFamily = override.FontFamily
	}
	if override.CodeFontFamily != "" {
		base.CodeFontFamily = override.CodeFontFamily
	}
	if override.FontSize > 0 {
		base.FontSize = override.FontSize
	}
	if override.LineHeight > 0 {
		base.LineHeight = override.LineHeight
	}
	if override.CodeSize > 0 {
		base.CodeSize = override.CodeSize
	}
	if override.CodeLineHeight > 0 {
		base.CodeLineHeight = override.CodeLineHeight
	}
	if override.CodeBlockPadding > 0 {
		base.CodeBlockPadding = override.CodeBlockPadding
	}
	if override.BlockSpacing > 0 {
		base.BlockSpacing = override.BlockSpacing
	}
	if override.ItemSpacing > 0 {
		base.ItemSpacing = override.ItemSpacing
	}
	for i := range base.HeadingScales {
		if override.HeadingScales[i] > 0 {
			base.HeadingScales[i] = override.HeadingScales[i]
		}
	}

	pick := func(dst *ui.Color, src ui.Color) {
		if !src.IsZero() {
			*dst = src
		}
	}
	pick(&base.Background, override.Background)
	pick(&base.Foreground, override.Foreground)
	pick(&base.Heading, override.Heading)
	pick(&base.Muted, override.Muted)
	pick(&base.Link, override.Link)
	pick(&base.LinkHover, override.LinkHover)
	pick(&base.Rule, override.Rule)
	pick(&base.Border, override.Border)
	pick(&base.Surface, override.Surface)
	pick(&base.Selection, override.Selection)
	pick(&base.CodeBackground, override.CodeBackground)
	pick(&base.CodeForeground, override.CodeForeground)
	pick(&base.CodeHeaderBg, override.CodeHeaderBg)
	pick(&base.CodeBorder, override.CodeBorder)
	pick(&base.InlineCodeBg, override.InlineCodeBg)
	pick(&base.InlineCodeFg, override.InlineCodeFg)
	pick(&base.InlineCodeBorder, override.InlineCodeBorder)
	pick(&base.HighlightBg, override.HighlightBg)
	pick(&base.HighlightFg, override.HighlightFg)
	pick(&base.QuoteBar, override.QuoteBar)
	pick(&base.QuoteFg, override.QuoteFg)
	pick(&base.QuoteBg, override.QuoteBg)
	pick(&base.TableHeaderBg, override.TableHeaderBg)
	pick(&base.TableStripeBg, override.TableStripeBg)
	pick(&base.TableBorder, override.TableBorder)
	pick(&base.CheckboxBg, override.CheckboxBg)
	pick(&base.CheckboxBorder, override.CheckboxBorder)
	pick(&base.CheckboxCheckedBg, override.CheckboxCheckedBg)
	pick(&base.CheckboxCheckFg, override.CheckboxCheckFg)
	pick(&base.MathInk, override.MathInk)
	pick(&base.MathError, override.MathError)
	pick(&base.MathBg, override.MathBg)
	pick(&base.CalloutNote, override.CalloutNote)
	pick(&base.CalloutTip, override.CalloutTip)
	pick(&base.CalloutImportant, override.CalloutImportant)
	pick(&base.CalloutWarning, override.CalloutWarning)
	pick(&base.CalloutCaution, override.CalloutCaution)
	for i := range base.Tokens {
		if !override.Tokens[i].IsZero() {
			base.Tokens[i] = override.Tokens[i]
		}
	}
	return base
}

// TokenColor returns the syntax highlight color for kind in O(1).
func (t *Theme) TokenColor(kind limn.TokenKind) ui.Color {
	if int(kind) < len(t.Tokens) && !t.Tokens[kind].IsZero() {
		return t.Tokens[kind]
	}
	if !t.CodeForeground.IsZero() {
		return t.CodeForeground
	}
	return t.Foreground
}

// CalloutColor returns the semantic accent color for a GitHub Alert callout kind.
func (t *Theme) CalloutColor(kind ast.CalloutKind) ui.Color {
	switch kind {
	case ast.CalloutTip:
		return t.CalloutTip
	case ast.CalloutImportant:
		return t.CalloutImportant
	case ast.CalloutWarning:
		return t.CalloutWarning
	case ast.CalloutCaution:
		return t.CalloutCaution
	default:
		return t.CalloutNote
	}
}

func (t *Theme) codeFontSize() float32 {
	if t.CodeSize <= 0 {
		return t.FontSize * 0.88
	}
	if t.CodeSize <= 2.5 {
		return t.FontSize * t.CodeSize
	}
	return t.CodeSize
}

func (t *Theme) codeBlockPad() float32 {
	if t.CodeBlockPadding <= 0 {
		return 12
	}
	if t.CodeBlockPadding <= 2.5 {
		return max(t.FontSize*t.CodeBlockPadding, 1)
	}
	return t.CodeBlockPadding
}

func (t *Theme) blockGap() float32 {
	if t.BlockSpacing <= 0 {
		return t.FontSize * 0.85
	}
	if t.BlockSpacing <= 3.5 {
		return t.FontSize * t.BlockSpacing
	}
	return t.BlockSpacing
}

func (t *Theme) itemGap() float32 {
	if t.ItemSpacing <= 0 {
		return t.FontSize * 0.32
	}
	if t.ItemSpacing <= 3.5 {
		return t.FontSize * t.ItemSpacing
	}
	return t.ItemSpacing
}

func (t *Theme) headingSize(level int) float32 {
	idx := min(max(level-1, 0), 5)
	scale := t.HeadingScales[idx]
	if scale <= 0 {
		scale = 1
	}
	return t.FontSize * scale
}

func (t *Theme) hash() uint64 {
	h := fnv.New64a()
	var buf [16]byte
	writeF32 := func(v float32) {
		binary.LittleEndian.PutUint32(buf[:4], math.Float32bits(v))
		_, _ = h.Write(buf[:4])
	}
	writeCol := func(c ui.Color) {
		p := c.Premul()
		binary.LittleEndian.PutUint32(buf[0:4], math.Float32bits(p[0]))
		binary.LittleEndian.PutUint32(buf[4:8], math.Float32bits(p[1]))
		binary.LittleEndian.PutUint32(buf[8:12], math.Float32bits(p[2]))
		binary.LittleEndian.PutUint32(buf[12:16], math.Float32bits(p[3]))
		_, _ = h.Write(buf[:16])
	}
	_, _ = h.Write([]byte(t.FontFamily))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(t.CodeFontFamily))
	writeF32(t.FontSize)
	writeF32(t.LineHeight)
	writeF32(t.CodeSize)
	writeF32(t.CodeLineHeight)
	writeF32(t.CodeBlockPadding)
	writeF32(t.BlockSpacing)
	writeF32(t.ItemSpacing)
	for _, s := range t.HeadingScales {
		writeF32(s)
	}
	for _, c := range []ui.Color{
		t.Background, t.Foreground, t.Heading, t.Muted, t.Link, t.LinkHover,
		t.Rule, t.Border, t.Surface, t.Selection,
		t.CodeBackground, t.CodeForeground, t.CodeHeaderBg, t.CodeBorder,
		t.InlineCodeBg, t.InlineCodeFg, t.InlineCodeBorder,
		t.HighlightBg, t.HighlightFg,
		t.QuoteBar, t.QuoteFg, t.QuoteBg,
		t.TableHeaderBg, t.TableStripeBg, t.TableBorder,
		t.CheckboxBg, t.CheckboxBorder, t.CheckboxCheckedBg, t.CheckboxCheckFg,
		t.MathInk, t.MathError, t.MathBg,
		t.CalloutNote, t.CalloutTip, t.CalloutImportant, t.CalloutWarning, t.CalloutCaution,
	} {
		writeCol(c)
	}
	for _, c := range t.Tokens {
		writeCol(c)
	}
	return h.Sum64()
}

func withAlpha(c ui.Color, alpha float32) ui.Color {
	p := c.Premul()
	if p[3] <= 0 {
		return ui.RGBA(0, 0, 0, 0)
	}
	r := p[0] / p[3]
	g := p[1] / p[3]
	b := p[2] / p[3]
	return ui.RGBA(r, g, b, alpha)
}

func parseHexColor(s string) (ui.Color, bool) {
	s = strings.TrimSpace(strings.TrimPrefix(s, "#"))
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	switch len(s) {
	case 6:
		v, err := strconv.ParseUint(s, 16, 32)
		if err != nil {
			return ui.Color{}, false
		}
		return ui.Hex(uint32(v)), true
	case 8:
		v, err := strconv.ParseUint(s, 16, 32)
		if err != nil {
			return ui.Color{}, false
		}
		r := float32((v>>24)&0xFF) / 255.0
		g := float32((v>>16)&0xFF) / 255.0
		b := float32((v>>8)&0xFF) / 255.0
		a := float32(v&0xFF) / 255.0
		return ui.RGBA(r, g, b, a), true
	default:
		return ui.Color{}, false
	}
}
