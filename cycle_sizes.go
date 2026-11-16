package main

// Rectangle's CycleSize raw values are bit positions in selectedCycleSizes.
const (
	cycleTwoThirds       = 1 << 0
	cycleOneHalf         = 1 << 1
	cycleOneThird        = 1 << 2
	cycleOneQuarter      = 1 << 3
	cycleThreeQuarters   = 1 << 4
	validCycleSizeBits   = cycleTwoThirds | cycleOneHalf | cycleOneThird | cycleOneQuarter | cycleThreeQuarters
	defaultCycleSizeBits = cycleTwoThirds | cycleOneHalf | cycleOneThird
)

// Precompute each validated mask once; the listener reads these slices without
// allocating while processing unrelated actions or repeats.
var cycleFractionsByMask = func() [validCycleSizeBits + 1][]float64 {
	ordered := [...]struct {
		bit      int
		fraction float64
	}{
		{cycleOneHalf, .5},
		{cycleTwoThirds, 2.0 / 3},
		{cycleThreeQuarters, 3.0 / 4},
		{cycleOneQuarter, 1.0 / 4},
		{cycleOneThird, 1.0 / 3},
	}
	var result [validCycleSizeBits + 1][]float64
	for bits := range result {
		for _, size := range ordered {
			if bits&size.bit != 0 {
				result[bits] = append(result[bits], size.fraction)
			}
		}
	}
	return result
}()

// cycleSizeFractions follows Rectangle's sortedSelectedSizes ordering.
// Callers must not mutate the returned slice.
func cycleSizeFractions(bits int) []float64 {
	if bits < 0 || bits > validCycleSizeBits {
		return nil
	}
	return cycleFractionsByMask[bits]
}

// firstCycleSizeIndex returns the current index corresponding to the base
// half placement. When half is absent, the next repeat must wrap to the first
// selected entry, so the current index sits immediately before it.
func firstCycleSizeIndex(fractions []float64) int {
	if len(fractions) == 0 {
		return -1
	}
	for i, fraction := range fractions {
		if fraction == .5 {
			return i
		}
	}
	return len(fractions) - 1
}

// nextCycleSize advances a stored current index. Invalid or stale indices are
// reinitialized safely so settings reload can never index a previous list.
func nextCycleSize(fractions []float64, current int) (float64, int, bool) {
	if len(fractions) == 0 {
		return .5, -1, false
	}
	if current < 0 || current >= len(fractions) {
		current = 0
	} else {
		current = (current + 1) % len(fractions)
	}
	return fractions[current], current, true
}
