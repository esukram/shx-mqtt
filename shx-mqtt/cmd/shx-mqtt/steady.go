package main

import "math"

const (
	// steadyReads is the number of reads in a row that must differ from the
	// shown value before a small change counts.
	steadyReads = 4
	// largeChange is the change in tenths of a degree that always counts at
	// once. It is more than one measuring step of the controller, see
	// docs/records.md.
	largeChange = 10
)

// steady is a filter for the values of one temperature input. The controller
// measures in coarse steps, so a temperature between two steps flips between
// them. The filter shows a small change only after steadyReads.
type steady struct {
	shown   *float64
	differs int // number of reads in a row that differ from shown
}

// next returns the value to show after a read of value, which is nil if it is
// not valid.
func (s *steady) next(value *float64) *float64 {
	if value != nil && s.shown != nil {
		// Rounded, because the difference of two tenths is not exact.
		change := math.Round(math.Abs(*value-*s.shown) * 10)
		if change == 0 {
			s.differs = 0
			return s.shown
		}
		s.differs++
		if change < largeChange && s.differs < steadyReads {
			return s.shown
		}
	}
	s.shown, s.differs = value, 0
	return value
}
