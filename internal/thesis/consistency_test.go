package thesis

import (
	"fmt"
	"testing"

	"diasim/pkg/core"
	"diasim/pkg/metrics"
)

// TestMetricsMatchThesis: on the regression scenarios, the standard
// measures of package metrics, computed from the outputs, agree with the
// measures of the thesis, computed from the nodes' state. Where the
// definitions differ (the recognised leader: the thesis reads the internal
// variable, metrics the declared output), the differences are counted and
// reported, not failed.
func TestMetricsMatchThesis(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the regression scenarios")
	}
	ids := IDs()
	leaderDiff := map[string]int{}
	for _, r := range scenarioRuns() {
		cfg := r.cfg()
		sim := core.New(cfg)
		sim.Run()
		var algo, campaign string
		fmt.Sscanf(r.name, "%s %s", &campaign, &algo)
		if campaign == "broadcast" {
			old := BroadcastOutcome(sim, algo)
			if got := metrics.ValidityRate(sim, ids, CorrectValue); got != old.DeliveryRate() {
				t.Errorf("%s: validity rate %.4f, thesis delivery rate %.4f", r.name, got, old.DeliveryRate())
			}
			if got := metrics.AgreementRate(sim, ids); got != old.AgreementRate() {
				t.Errorf("%s: agreement rate %.4f, thesis %.4f", r.name, got, old.AgreementRate())
			}
			continue
		}
		old := ElectionOutcome(sim, algo)
		ordered := algo != "bully"
		if got := metrics.ValuesCorrectRate(sim, ids, Values, ordered); got != old.ValuesCorrect {
			t.Errorf("%s: values correct %.4f, thesis %.4f", r.name, got, old.ValuesCorrect)
		}
		if got := metrics.ValuesCommittedRate(sim, ids, Values); got != old.ValuesCommitted {
			t.Errorf("%s: values committed %.4f, thesis %.4f", r.name, got, old.ValuesCommitted)
		}
		if got := metrics.LeaderAgreementRate(sim, ids); got != old.LeaderAgreement {
			leaderDiff[algo]++
		}
	}
	if len(leaderDiff) > 0 {
		t.Logf("leader agreement differs (declared leader vs internal variable) in %v runs", leaderDiff)
	}
}
