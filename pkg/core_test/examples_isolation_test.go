package core_test

import (
	"fmt"
	"io"
	"testing"

	"diasim/examples/bracha"
	"diasim/examples/bully"
	"diasim/examples/flooding"
	"diasim/examples/flooding_naive"
	"diasim/examples/raft"
	"diasim/pkg/core"
	"diasim/pkg/topology"
)

// TestExamplesRespectPayloadIsolation runs every example with the payload
// isolation check enabled, without failures and with a crash–recovery, in
// both engines: no example may modify a payload after sending it or modify
// a payload it received.
func TestExamplesRespectPayloadIsolation(t *testing.T) {
	ids := nodeIDs("N0", "N1", "N2", "N3", "N4", "N5", "N6")
	values := []any{"v1", "v2", "v3"}
	algos := map[string]core.Algorithm{
		"flooding_naive": &flooding_naive.Algorithm{Initiator: ids[0], Value: "x"},
		"flooding":       &flooding.Algorithm{Initiator: ids[0], Value: "x"},
		"bracha":         &bracha.Algorithm{Broadcaster: ids[0], Value: "x", F: 2},
		"bully":          &bully.Algorithm{Initiator: ids[0], Values: values},
		"raft":           &raft.Algorithm{Initiator: ids[0], Values: values},
		"raft_pvcq":      &raft.Algorithm{Initiator: ids[0], Values: values, PreVote: true, CheckQuorum: true},
	}
	for _, name := range []string{"flooding_naive", "flooding", "bracha", "bully", "raft", "raft_pvcq"} {
		for _, mode := range bothModes {
			for _, crash := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/crash=%v", name, mode, crash), func(t *testing.T) {
					cfg := core.SimConfig{
						Nodes: ids, Topology: topology.FullMesh(ids), Algorithm: algos[name],
						Delay: &core.SeededDelay{Min: 1, Max: 10}, Seed: 3,
						LogOutput: io.Discard, Mode: mode, MaxSteps: 20000, MaxTime: 600,
						CheckPayloadIsolation: true,
					}
					if crash {
						cfg.ScheduledCrashes = map[core.NodeID]int64{ids[6]: 4}
						cfg.ScheduledRecoveries = map[core.NodeID]int64{ids[6]: 30}
					}
					sim := core.New(cfg)
					sim.Run()
					if got := payloadViolations(sim); len(got) != 0 {
						t.Errorf("payload isolation violated: %v", got)
					}
				})
			}
		}
	}
}
