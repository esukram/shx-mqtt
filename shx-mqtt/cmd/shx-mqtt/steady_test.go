package main

import (
	"math"
	"slices"
	"testing"
)

func TestSteady(t *testing.T) {
	none := math.Inf(1) // no valid value
	for name, test := range map[string]struct{ reads, want []float64 }{
		"flicker":                  {[]float64{20, 20.6, 20, 20.6, 20.6, 20.6, 20, 20.6}, []float64{20, 20, 20, 20, 20, 20, 20, 20}},
		"small change that stays":  {[]float64{20, 19.5, 19.5, 19.5, 19.5, 20}, []float64{20, 20, 20, 20, 19.5, 19.5}},
		"slow rise":                {[]float64{20, 20.1, 20.2, 20.3, 20.4, 20.5}, []float64{20, 20, 20, 20, 20.4, 20.4}},
		"largest small change":     {[]float64{20, 20.9, 20}, []float64{20, 20, 20}},
		"large change":             {[]float64{20, 21, 15}, []float64{20, 21, 15}},
		"large change, not exact":  {[]float64{16.4, 15.4}, []float64{16.4, 15.4}}, // the difference is less than 1 as a float64
		"large change after small": {[]float64{20, 20.6, 21.1, 20.6}, []float64{20, 20, 21.1, 21.1}},
		"no valid value":           {[]float64{20, 20.6, none, 20.6, 20}, []float64{20, 20, none, 20.6, 20.6}},
		"no valid value at first":  {[]float64{none, 20, 20.6}, []float64{none, 20, 20}},
	} {
		t.Run(name, func(t *testing.T) {
			var s steady
			var got []float64
			for _, read := range test.reads {
				value := &read
				if read == none {
					value = nil
				}
				if value = s.next(value); value == nil {
					value = &none
				}
				got = append(got, *value)
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("got %v, want %v", got, test.want)
			}
		})
	}
}
