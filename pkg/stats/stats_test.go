package stats

import (
	"math"
	"testing"
)

func near(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %.6f, want %.6f", what, got, want)
	}
}

// Reference values: Newcombe (1998), Statistics in Medicine 17:857, table I
// (Wilson score interval, method 3).
func TestWilson(t *testing.T) {
	cases := []struct {
		s, n   int
		lo, hi float64
	}{
		{81, 263, 0.2553, 0.3662},
		{15, 148, 0.0624, 0.1605},
		{0, 20, 0.0000, 0.1611},
		{1, 29, 0.0061, 0.1718},
		{29, 29, 0.8830, 1.0000},
	}
	for _, c := range cases {
		w := Wilson(c.s, c.n, 0.95)
		near(t, "lo", w.Lo, c.lo, 6e-5)
		near(t, "hi", w.Hi, c.hi, 6e-5)
	}
	// the rule of three: zero out of R, upper bound about 3/R
	near(t, "0/100 upper", Wilson(0, 100, 0.95).Hi, 0.037, 0.001)
	if !NeedMore(5, 10, 0.95, 0.05) || NeedMore(500, 1000, 0.95, 0.05) {
		t.Errorf("sequential stopping")
	}
}

// Reference values of Student's t quantiles (standard tables).
func TestTQuantile(t *testing.T) {
	near(t, "t(.975, 9)", TQuantile(0.975, 9), 2.262157, 1e-5)
	near(t, "t(.975, 29)", TQuantile(0.975, 29), 2.045230, 1e-5)
	near(t, "t(.95, 1)", TQuantile(0.95, 1), 6.313752, 1e-4)
	near(t, "t(.025, 9)", TQuantile(0.025, 9), -2.262157, 1e-5)
}

func TestDescribe(t *testing.T) {
	s := Describe([]float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, 0.95)
	near(t, "mean", s.Mean, 5.5, 1e-12)
	near(t, "sd", s.SD, 3.027650, 1e-6)
	near(t, "mean lo", s.MeanLo, 3.334149, 1e-5)
	near(t, "mean hi", s.MeanHi, 7.665851, 1e-5)
	near(t, "q95", s.Q95, 9.55, 1e-12) // R: quantile(1:10, .95)
	near(t, "median", Quantile([]float64{4, 1, 3, 2}, 0.5), 2.5, 1e-12)
}

// Reference: Freireich et al. (1963), 6-MP arm, the textbook Kaplan–Meier
// example (Kleinbaum & Klein, Survival Analysis, ch. 2).
func TestKaplanMeier(t *testing.T) {
	times := []float64{6, 6, 6, 6, 7, 9, 10, 10, 11, 13, 16, 17, 19, 20, 22, 23, 25, 32, 32, 34, 35}
	obs := []bool{true, true, true, false, true, false, true, false, false, true, true, false, false, false, true, true, false, false, false, false, false}
	sv := KaplanMeier(times, obs, 0.95)
	want := map[float64]float64{6: 0.857, 7: 0.807, 10: 0.753, 13: 0.690, 16: 0.627, 22: 0.538, 23: 0.448}
	for _, st := range sv.Steps {
		near(t, "S", st.S, want[st.T], 6e-4)
	}
	if len(sv.Steps) != len(want) || sv.Events != 9 {
		t.Errorf("steps %d events %d", len(sv.Steps), sv.Events)
	}
	if m, ok := sv.Median(); !ok || m != 23 {
		t.Errorf("median = %v %v, want 23", m, ok)
	}
	near(t, "S(15)", sv.At(15), 0.690, 6e-4)
	st := sv.Steps[0] // Greenwood with log-log transform at t=6 (R survival, conf.type="log-log")
	near(t, "lo(6)", st.Lo, 0.620, 2e-3)
	near(t, "hi(6)", st.Hi, 0.952, 2e-3)
	if _, ok := KaplanMeier([]float64{5, 9}, []bool{false, false}, 0.95).Median(); ok {
		t.Errorf("median with only censored observations")
	}
}

// With 10 runs the survival reaches exactly 0.5 after 5 events, but the
// product of the fractions is a rounding error above it: the median is
// still the time of the fifth event.
func TestKaplanMeierMedianAtExactHalf(t *testing.T) {
	times := []float64{118, 119, 119, 120, 120, 121, 121, 123, 124, 228}
	observed := make([]bool, len(times))
	for i := range observed {
		observed[i] = true
	}
	if m, ok := KaplanMeier(times, observed, 0.95).Median(); !ok || m != 120 {
		t.Errorf("median = %v %v, want 120", m, ok)
	}
}

// TestQuantileEdges: quantiles outside [0, 1] are the extremes, and the t
// quantile of a probability outside (0, 1) is not a number.
func TestQuantileEdges(t *testing.T) {
	xs := []float64{3, 1, 2}
	for q, want := range map[float64]float64{-0.5: 1, 0: 1, 1: 3, 1.5: 3} {
		if got := Quantile(xs, q); got != want {
			t.Errorf("Quantile(%v) = %v, want %v", q, got, want)
		}
	}
	for _, p := range []float64{0, 1, 95, -1, math.NaN()} {
		if got := TQuantile(p, 5); !math.IsNaN(got) {
			t.Errorf("TQuantile(%v) = %v, want NaN", p, got)
		}
	}
}
