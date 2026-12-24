package ast

// Span represents a half-open byte range [Start, End) in the original Markdown source.
type Span struct {
	Start int
	End   int
}

// IsValid reports whether the span has non-negative bounds with Start <= End.
func (s Span) IsValid() bool {
	return s.Start >= 0 && s.End >= s.Start
}

// Len returns the byte length of the span, or 0 if invalid.
func (s Span) Len() int {
	if s.End <= s.Start {
		return 0
	}
	return s.End - s.Start
}

// Empty reports whether the span covers zero bytes.
func (s Span) Empty() bool {
	return s.End <= s.Start
}

// Contains reports whether byte offset falls inside [Start, End).
func (s Span) Contains(offset int) bool {
	return offset >= s.Start && offset < s.End
}

// Slice returns the substring of src covered by s, clamped safely to src bounds.
func (s Span) Slice(src string) string {
	start := s.Start
	end := s.End
	if start < 0 {
		start = 0
	}
	if end > len(src) {
		end = len(src)
	}
	if start >= end {
		return ""
	}
	return src[start:end]
}
