package conv

import "math"

// cubicFitControls converts an open, chord-length, natural cubic interpolant to
// its clamped B-spline representation. DXF readers can draw the curve from these
// knots and controls even if they do not interpolate fit points themselves.
func cubicFitControls(points [][3]float64) ([]float64, [][3]float64) {
	n := len(points)
	if n < 2 || points[0] == points[n-1] {
		return nil, nil
	}
	h := make([]float64, n-1)
	knots := make([]float64, n+6)
	for i := range h {
		a, b := points[i], points[i+1]
		h[i] = math.Hypot(math.Hypot(b[0]-a[0], b[1]-a[1]), b[2]-a[2])
		knots[i+4] = knots[i+3] + h[i]
		if !(knots[i+4] > knots[i+3]) || math.IsInf(knots[i+4], 0) {
			return nil, nil
		}
	}
	for i := n + 3; i < len(knots); i++ {
		knots[i] = knots[n+2]
	}

	// Solve the tridiagonal interpolation equations for the second derivatives.
	// Natural boundary conditions set both endpoint derivatives of order two to zero.
	second := make([][3]float64, n)
	upper := make([]float64, n)
	for i := 1; i < n-1; i++ {
		left, right := h[i-1], h[i]
		pivot := 2*(left+right) - left*upper[i-1]
		upper[i] = right / pivot
		for axis := range 3 {
			before := (points[i][axis] - points[i-1][axis]) / left
			after := (points[i+1][axis] - points[i][axis]) / right
			second[i][axis] = (6*(after-before) - left*second[i-1][axis]) / pivot
		}
	}
	for i := n - 2; i > 0; i-- {
		for axis := range 3 {
			second[i][axis] -= upper[i] * second[i+1][axis]
		}
	}

	controls := make([][3]float64, n+2)
	controls[0], controls[n+1] = points[0], points[n-1]
	for i, p := range points {
		var left, right float64 // repeated end knots give zero intervals
		if i > 0 {
			left = h[i-1]
		}
		if i+1 < n {
			right = h[i]
		}
		for axis := range 3 {
			var tangent float64
			if i+1 < n {
				tangent = (points[i+1][axis]-p[axis])/right - right*(2*second[i][axis]+second[i+1][axis])/6
			} else {
				tangent = (p[axis]-points[i-1][axis])/left + left*(second[i-1][axis]+2*second[i][axis])/6
			}
			// Evaluate the cubic blossom at the previous, current and next knot.
			controls[i+1][axis] = p[axis] + (right-left)*tangent/3 - left*right*second[i][axis]/6
		}
	}
	return knots, controls
}
