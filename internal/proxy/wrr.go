package balancer

import (
	"sync"
)

type WeightedTarget struct {
	Name   string
	URL    string
	Weight float64
}

// Smooth weighted round-robin based on nginx algorithm.
type SmoothWRR struct {
	mu      sync.Mutex
	targets []WeightedTarget
	cw      []float64
	total   float64
}

func NewSmoothWRR(targets []WeightedTarget) *SmoothWRR {
	b := &SmoothWRR{}
	b.UpdateTargets(targets)
	return b
}

func (b *SmoothWRR) UpdateTargets(targets []WeightedTarget) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.targets = make([]WeightedTarget, len(targets))
	copy(b.targets, targets)
	b.cw = make([]float64, len(targets))
	b.total = 0
	for i, t := range targets {
		if t.Weight < 0 {
			t.Weight = 0
		}
		b.total += t.Weight
		b.cw[i] = 0
	}
	if b.total == 0 && len(targets) > 0 {
		// fallback equal weights
		b.total = float64(len(targets))
		for i := range b.targets {
			b.targets[i].Weight = 1
		}
	}
}

func (b *SmoothWRR) Next() *WeightedTarget {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.targets) == 0 {
		return nil
	}
	best := -1
	for i := range b.targets {
		b.cw[i] += b.targets[i].Weight
		if best == -1 || b.cw[i] > b.cw[best] {
			best = i
		}
	}
	b.cw[best] -= b.total
	t := b.targets[best]
	return &t
}
