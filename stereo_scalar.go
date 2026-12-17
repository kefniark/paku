//go:build !goexperiment.simd

package paku

// Without the SIMD experiment Read handles the entire buffer.
func midSideVectors(mid, side []int16) int { return 0 }
