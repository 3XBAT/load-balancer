package ml

import (
	"math"
	"math/rand"
)

// KMeans clusters 1-D points for simplicity (e.g., latencies or RPS).
func KMeans1D(values []float64, k int, iters int) ([]float64, []int) {
	n := len(values)
	if n == 0 || k <= 0 {
		return nil, nil
	}
	if k > n {
		k = n
	}
	centers := make([]float64, k)
	for i := 0; i < k; i++ {
		centers[i] = values[rand.Intn(n)]
	}
	assign := make([]int, n)
	for t := 0; t < iters; t++ {
		// assignment step
		for i, v := range values {
			minD := math.MaxFloat64
			minJ := 0
			for j, c := range centers {
				d := math.Abs(v - c)
				if d < minD {
					minD = d
					minJ = j
				}
			}
			assign[i] = minJ
		}
		// update step
		counts := make([]int, k)
		sums := make([]float64, k)
		for i, v := range values {
			j := assign[i]
			sums[j] += v
			counts[j]++
		}
		for j := 0; j < k; j++ {
			if counts[j] > 0 {
				centers[j] = sums[j] / float64(counts[j])
			}
		}
	}
	return centers, assign
}
