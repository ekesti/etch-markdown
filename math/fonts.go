// Package math renders TeX and Typst mathematical formulas onto Etch's retained
// 2D Canvas using github.com/caelyreth/untie v0.5.3.
//
// It ships with an embedded STIX Two Math OpenType font (SIL OFL 1.1) so math
// renders crisply out of the box on macOS, Linux, and Windows with CGO_ENABLED=0
// and zero external asset setup. Callers may also supply custom math, text, or
// fallback fonts through WithFontSet, WithFontBytes, WithFontFS, or
// WithFontSourceConfig.
package math

import (
	_ "embed"
	"sync"

	"github.com/caelyreth/untie"
)

//go:embed fonts/STIXTwoMath-Regular.otf
var embeddedSTIXTwoMath []byte

const defaultMathFontID = "stix-two-math-regular"

var (
	defaultFontOnce sync.Once
	defaultFonts    *untie.FontSet
	defaultFontErr  error
)

// DefaultFontBytes returns a read-only view of the embedded STIX Two Math
// OpenType font bytes (SIL Open Font License 1.1). Callers must not mutate
// the returned slice.
func DefaultFontBytes() []byte {
	return embeddedSTIXTwoMath
}

// DefaultFontSet lazily prepares and returns the process-wide default Untie
// FontSet backed by the embedded STIX Two Math font. The returned FontSet is
// immutable and safe for concurrent use.
func DefaultFontSet() (*untie.FontSet, error) {
	defaultFontOnce.Do(func() {
		defaultFonts, defaultFontErr = untie.LoadMathFont(
			embeddedSTIXTwoMath,
			untie.WithFontID(defaultMathFontID),
		)
	})
	return defaultFonts, defaultFontErr
}
