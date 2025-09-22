package ml

// Simple online linear regression y = a*x + b using least squares over a sliding window.
// For simplicity, we compute coefficients on demand from provided (x,y) points.

type Point struct {
	X float64
	Y float64
}

// FitLinearAB returns slope a and intercept b.
func FitLinearAB(points []Point) (float64, float64) {
	n := float64(len(points))
	if len(points) == 0 {
		return 0, 0
	}
	var sumX, sumY, sumXY, sumXX float64
	for _, p := range points {
		sumX += p.X
		sumY += p.Y
		sumXY += p.X * p.Y
		sumXX += p.X * p.X
	}
	denom := n*sumXX - sumX*sumX
	if denom == 0 {
		return 0, sumY / n
	}
	a := (n*sumXY - sumX*sumY) / denom
	b := (sumY - a*sumX) / n
	return a, b
}

func PredictLinear(a, b, x float64) float64 {
	return a*x + b
}
