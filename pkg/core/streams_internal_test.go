package core

import (
	"math"
	"testing"
)

// Statistical sanity of the derived streams: the seeds of nearby inputs
// never collide, and the first draws of the streams of consecutive seeds
// look uniform and uncorrelated (the old scheme, Seed + i + 1, made the
// streams of seed s, process i+1 and seed s+1, process i identical).
func TestStreamSeedsDistinct(t *testing.T) {
	seen := map[[2]uint64]string{}
	for seed := int64(0); seed < 50; seed++ {
		for rep := 0; rep < 5; rep++ {
			rs := newStreams(seed, rep)
			for _, comp := range []string{streamDelays, streamFailures, streamAdversary, streamAlgorithm} {
				for i := 0; i < 20; i++ {
					node := NodeID(string(rune('A' + i)))
					a, b := rs.key(comp, node)
					k := [2]uint64{a, b}
					what := comp + "/" + string(node)
					if prev, dup := seen[k]; dup {
						t.Fatalf("stream %s of seed %d replication %d collides with %s", what, seed, rep, prev)
					}
					seen[k] = what
				}
			}
		}
	}
}

func TestStreamsUniformAndUncorrelated(t *testing.T) {
	const n, bins = 20000, 20
	counts := make([]float64, bins)
	var prev, sx, sy, sxy, sxx, syy float64
	for seed := 0; seed < n; seed++ {
		x := newStreams(int64(seed), 0).rand(streamAlgorithm, "N0").Float64()
		counts[int(x*bins)]++
		if seed > 0 { // correlation between the streams of seed and seed-1
			sx, sy, sxy, sxx, syy = sx+prev, sy+x, sxy+prev*x, sxx+prev*prev, syy+x*x
		}
		prev = x
	}
	chi2 := 0.0
	for _, c := range counts {
		e := float64(n) / bins
		chi2 += (c - e) * (c - e) / e
	}
	if chi2 > 43.8 { // 99.9th percentile of chi-square with 19 degrees of freedom
		t.Errorf("first draws not uniform: chi2 = %.1f", chi2)
	}
	m := float64(n - 1)
	r := (m*sxy - sx*sy) / math.Sqrt((m*sxx-sx*sx)*(m*syy-sy*sy))
	if math.Abs(r) > 4/math.Sqrt(m) {
		t.Errorf("streams of consecutive seeds correlated: r = %.4f", r)
	}
}
