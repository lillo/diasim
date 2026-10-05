// Package stats has the statistics of DIASIM's experiment campaigns
// (package experiment uses it to aggregate measures and run analyses):
//
//   - proportions: Wilson computes the Wilson score interval (E. B.
//     Wilson, 1927), which stays inside [0, 1] and keeps its coverage near
//     0 and 1, where the normal approximation fails — the common case of a
//     property that holds in every run; NeedMore is the sequential
//     stopping rule on its half-width;
//   - numbers: Describe gives the mean with a Student t interval, the
//     standard deviation, the median and upper quantiles; Quantile
//     interpolates between order statistics; TQuantile is the quantile of
//     Student's t;
//   - times with censoring: KaplanMeier estimates the survival function
//     S(t) = P(T > t) when some runs end before the event (E. L. Kaplan and
//     P. Meier, 1958), with Greenwood's variance and the log-log transform
//     for the pointwise intervals; Survival.Median and Survival.At read it;
//   - paired comparisons on the same replications: McNemar on the
//     discordant pairs of two binary outcomes (exact binomial for few
//     pairs), Wilcoxon signed-rank on the differences of two numbers (exact
//     for small samples without ties).
//
// Everything is in the standard library: no dependency.
package stats

import (
	"math"
	"sort"
)

// z returns the two-sided normal quantile for a confidence level (1.96 for
// 0.95).
func z(conf float64) float64 { return math.Sqrt2 * math.Erfinv(conf) }

// ── Proportions ──────────────────────────────────────────────────────────────

// Proportion is an estimated probability with its interval.
type Proportion struct {
	Successes, N int     // successes out of N trials
	P, Lo, Hi    float64 // the estimate Successes/N and its interval [Lo, Hi]
}

// Wilson estimates a proportion with the Wilson score interval at the given
// confidence (e.g. 0.95). With no successes the upper bound is the useful
// figure (about 3/N at 95%).
func Wilson(successes, n int, conf float64) Proportion {
	pr := Proportion{Successes: successes, N: n}
	if n == 0 {
		pr.Hi = 1
		return pr
	}
	zz := z(conf)
	p := float64(successes) / float64(n)
	nn := float64(n)
	den := 1 + zz*zz/nn
	center := (p + zz*zz/(2*nn)) / den
	half := zz / den * math.Sqrt(p*(1-p)/nn+zz*zz/(4*nn*nn))
	pr.P, pr.Lo, pr.Hi = p, math.Max(0, center-half), math.Min(1, center+half)
	if successes == 0 {
		pr.Lo = 0
	}
	if successes == n {
		pr.Hi = 1
	}
	return pr
}

// NeedMore reports whether a proportion needs more replications to reach a
// Wilson interval of half-width at most halfWidth (sequential stopping).
func NeedMore(successes, n int, conf, halfWidth float64) bool {
	w := Wilson(successes, n, conf)
	return (w.Hi-w.Lo)/2 > halfWidth
}

// ── Means and quantiles ──────────────────────────────────────────────────────

// Summary describes a sample of numbers.
type Summary struct {
	N                int     // sample size
	Mean, SD         float64 // mean and sample standard deviation (n-1)
	MeanLo, MeanHi   float64 // confidence interval of the mean (Student t)
	Min, Median, Max float64 // order statistics
	Q05, Q95, Q99    float64 // quantiles 0.05, 0.95, 0.99
}

// Describe summarizes a sample at the given confidence (e.g. 0.95). With a
// single observation the interval of the mean is that observation; an empty
// sample gives the zero Summary.
func Describe(xs []float64, conf float64) Summary {
	s := Summary{N: len(xs)}
	if len(xs) == 0 {
		return s
	}
	sorted := append([]float64(nil), xs...)
	sort.Float64s(sorted)
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	s.Mean = sum / float64(len(xs))
	if len(xs) > 1 {
		ss := 0.0
		for _, x := range xs {
			ss += (x - s.Mean) * (x - s.Mean)
		}
		s.SD = math.Sqrt(ss / float64(len(xs)-1))
		half := TQuantile((1+conf)/2, float64(len(xs)-1)) * s.SD / math.Sqrt(float64(len(xs)))
		s.MeanLo, s.MeanHi = s.Mean-half, s.Mean+half
	} else {
		s.MeanLo, s.MeanHi = s.Mean, s.Mean
	}
	s.Min, s.Max = sorted[0], sorted[len(sorted)-1]
	s.Median = quantileSorted(sorted, 0.5)
	s.Q05, s.Q95, s.Q99 = quantileSorted(sorted, 0.05), quantileSorted(sorted, 0.95), quantileSorted(sorted, 0.99)
	return s
}

// Quantile returns the q-quantile of a sample, interpolating linearly
// between order statistics (the default of R and NumPy); NaN for an empty
// sample.
func Quantile(xs []float64, q float64) float64 {
	sorted := append([]float64(nil), xs...)
	sort.Float64s(sorted)
	return quantileSorted(sorted, q)
}

func quantileSorted(s []float64, q float64) float64 {
	if len(s) == 0 {
		return math.NaN()
	}
	h := q * float64(len(s)-1)
	lo := math.Floor(h)
	if int(lo)+1 >= len(s) {
		return s[len(s)-1]
	}
	return s[int(lo)] + (h-lo)*(s[int(lo)+1]-s[int(lo)])
}

// TQuantile returns the p-quantile of Student's t with df degrees of
// freedom.
func TQuantile(p, df float64) float64 {
	if p == 0.5 {
		return 0
	}
	if p < 0.5 {
		return -TQuantile(1-p, df)
	}
	lo, hi := 0.0, 1.0
	for tCDF(hi, df) < p {
		hi *= 2
	}
	for i := 0; i < 200; i++ {
		mid := (lo + hi) / 2
		if tCDF(mid, df) < p {
			lo = mid
		} else {
			hi = mid
		}
	}
	return (lo + hi) / 2
}

// tCDF is the distribution function of Student's t, for t >= 0.
func tCDF(t, df float64) float64 {
	x := df / (df + t*t)
	return 1 - 0.5*regIncBeta(df/2, 0.5, x)
}

// regIncBeta is the regularized incomplete beta function I_x(a, b).
func regIncBeta(a, b, x float64) float64 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}
	lg := func(v float64) float64 { r, _ := math.Lgamma(v); return r }
	front := math.Exp(lg(a+b) - lg(a) - lg(b) + a*math.Log(x) + b*math.Log(1-x))
	if x < (a+1)/(a+b+2) {
		return front * betaCF(a, b, x) / a
	}
	return 1 - front*betaCF(b, a, 1-x)/b
}

// betaCF evaluates the continued fraction of the incomplete beta function
// (modified Lentz's method).
func betaCF(a, b, x float64) float64 {
	const tiny = 1e-300
	c, d := 1.0, 1-(a+b)*x/(a+1)
	if math.Abs(d) < tiny {
		d = tiny
	}
	d = 1 / d
	h := d
	for m := 1; m < 300; m++ {
		mf := float64(m)
		num := mf * (b - mf) * x / ((a + 2*mf - 1) * (a + 2*mf))
		d, c = 1+num*d, 1+num/c
		d, c = 1/clampTiny(d), clampTiny(c)
		h *= d * c
		num = -(a + mf) * (a + b + mf) * x / ((a + 2*mf) * (a + 2*mf + 1))
		d, c = 1+num*d, 1+num/c
		d, c = 1/clampTiny(d), clampTiny(c)
		del := d * c
		h *= del
		if math.Abs(del-1) < 1e-15 {
			break
		}
	}
	return h
}

func clampTiny(v float64) float64 {
	if math.Abs(v) < 1e-300 {
		return 1e-300
	}
	return v
}

// ── Survival with censoring ──────────────────────────────────────────────────

// Survival is a Kaplan–Meier estimate of S(t) = P(T > t) when some
// observations are censored: the run ended before the event (no violation,
// no delivery within the horizon).
type Survival struct {
	Steps  []SurvivalStep // S just after each event time, in increasing time
	N      int            // observations
	Events int            // observations with the event
}

// SurvivalStep is S just after an event time, with a confidence interval
// (Greenwood, log-log transform).
type SurvivalStep struct {
	T         float64 // the event time
	S, Lo, Hi float64 // S(T) and its confidence interval
	AtRisk    int     // observations with time >= T
	Events    int     // events at T
}

// KaplanMeier estimates the survival function at the given confidence
// (e.g. 0.95); observed[i] is false for a censored time (the event had not
// happened by times[i]).
func KaplanMeier(times []float64, observed []bool, conf float64) Survival {
	type obs struct {
		t  float64
		ev bool
	}
	os := make([]obs, len(times))
	sv := Survival{N: len(times)}
	for i := range times {
		os[i] = obs{times[i], observed[i]}
		if observed[i] {
			sv.Events++
		}
	}
	// at equal times, events come before censorings
	sort.Slice(os, func(i, j int) bool {
		if os[i].t != os[j].t {
			return os[i].t < os[j].t
		}
		return os[i].ev && !os[j].ev
	})
	zz := z(conf)
	s, green := 1.0, 0.0
	atRisk := len(os)
	for i := 0; i < len(os); {
		t, d, c := os[i].t, 0, 0
		for ; i < len(os) && os[i].t == t; i++ {
			if os[i].ev {
				d++
			} else {
				c++
			}
		}
		if d > 0 {
			s *= 1 - float64(d)/float64(atRisk)
			if atRisk > d {
				green += float64(d) / (float64(atRisk) * float64(atRisk-d))
			}
			st := SurvivalStep{T: t, S: s, AtRisk: atRisk, Events: d, Lo: 0, Hi: 1}
			if s > 0 && s < 1 {
				se := math.Sqrt(green) / math.Abs(math.Log(s))
				st.Lo = math.Pow(s, math.Exp(zz*se))
				st.Hi = math.Pow(s, math.Exp(-zz*se))
			}
			sv.Steps = append(sv.Steps, st)
		}
		atRisk -= d + c
	}
	return sv
}

// At returns S(t).
func (sv Survival) At(t float64) float64 {
	s := 1.0
	for _, st := range sv.Steps {
		if st.T > t {
			break
		}
		s = st.S
	}
	return s
}

// Median returns the first time at which S drops to 0.5 or below, and false
// if it never does within the observations (too much censoring).
func (sv Survival) Median() (float64, bool) {
	for _, st := range sv.Steps {
		if st.S <= 0.5 {
			return st.T, true
		}
	}
	return 0, false
}

// ── Paired comparisons ───────────────────────────────────────────────────────

// McNemar tests whether two paired binary outcomes differ: b is the number
// of pairs where only A succeeded, c where only B did. It returns the
// two-sided p-value: exact (binomial) when b+c < 25, chi-square with
// continuity correction otherwise.
func McNemar(b, c int) float64 {
	n := b + c
	if n == 0 {
		return 1
	}
	if n < 25 {
		k := b
		if c < k {
			k = c
		}
		p := 0.0
		for i := 0; i <= k; i++ {
			p += binom(n, i)
		}
		p = 2 * p / math.Pow(2, float64(n))
		return math.Min(1, p)
	}
	x := math.Abs(float64(b-c)) - 1
	chi := x * x / float64(n)
	return math.Erfc(math.Sqrt(chi / 2))
}

func binom(n, k int) float64 {
	lg := func(v float64) float64 { r, _ := math.Lgamma(v); return r }
	return math.Round(math.Exp(lg(float64(n+1)) - lg(float64(k+1)) - lg(float64(n-k+1))))
}

// Wilcoxon is the signed-rank test on paired differences (A - B on the same
// replications): it returns V, the sum of the ranks of the positive
// differences, and the two-sided p-value — exact when there are at most 25
// non-zero differences and no ties, normal approximation otherwise. Zero
// differences are dropped.
func Wilcoxon(diffs []float64) (v float64, p float64) {
	var d []float64
	for _, x := range diffs {
		if x != 0 {
			d = append(d, x)
		}
	}
	n := len(d)
	if n == 0 {
		return 0, 1
	}
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	sort.Slice(idx, func(i, j int) bool { return math.Abs(d[idx[i]]) < math.Abs(d[idx[j]]) })
	ranks := make([]float64, n)
	ties := false
	tieCorr := 0.0
	for i := 0; i < n; {
		j := i
		for j+1 < n && math.Abs(d[idx[j+1]]) == math.Abs(d[idx[i]]) {
			j++
		}
		r := float64(i+j+2) / 2
		for k := i; k <= j; k++ {
			ranks[idx[k]] = r
		}
		if j > i {
			ties = true
			t := float64(j - i + 1)
			tieCorr += t*t*t - t
		}
		i = j + 1
	}
	for i, x := range d {
		if x > 0 {
			v += ranks[i]
		}
	}
	nn := float64(n)
	mean := nn * (nn + 1) / 4
	if !ties && n <= 25 {
		// exact: number of subsets of {1..n} with each rank sum
		max := n * (n + 1) / 2
		count := make([]float64, max+1)
		count[0] = 1
		for r := 1; r <= n; r++ {
			for s := max; s >= r; s-- {
				count[s] += count[s-r]
			}
		}
		total := math.Pow(2, nn)
		lo, hi := v, nn*(nn+1)/2-v
		if lo > hi {
			lo, hi = hi, lo
		}
		tail := 0.0
		for s := 0; s <= int(lo); s++ {
			tail += count[s]
		}
		return v, math.Min(1, 2*tail/total)
	}
	sd := math.Sqrt(nn*(nn+1)*(2*nn+1)/24 - tieCorr/48)
	zv := (math.Abs(v-mean) - 0.5) / sd
	return v, math.Erfc(zv / math.Sqrt2)
}
