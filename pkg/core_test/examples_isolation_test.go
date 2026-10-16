package core_test

import (
	"fmt"
	"io"
	"testing"

	"github.com/lillo/diasim/examples/broadcast/ackflood"
	"github.com/lillo/diasim/examples/broadcast/bracha"
	"github.com/lillo/diasim/examples/broadcast/naiveflood"
	"github.com/lillo/diasim/examples/consensus/raft"
	"github.com/lillo/diasim/examples/election/bully"
	"github.com/lillo/diasim/pkg/core"
	"github.com/lillo/diasim/pkg/topology"
)

// TestExamplesRespectPayloadIsolation runs every example with the payload
// isolation check enabled, without failures and with a crash–recovery, in
// both engines: no example may modify a payload after sending it or modify
// a payload it received.
func TestExamplesRespectPayloadIsolation(t *testing.T) {
	ids := nodeIDs("N0", "N1", "N2", "N3", "N4", "N5", "N6")
	values := []any{"v1", "v2", "v3"}
	algos := map[string]core.Algorithm{
		"flooding_naive": &naiveflood.Algorithm{Initiator: ids[0], Value: "x"},
		"flooding":       &ackflood.Algorithm{Initiator: ids[0], Value: "x"},
		"bracha":         &bracha.Algorithm{Broadcaster: ids[0], Value: "x", F: 2},
		"bully":          &bully.Algorithm{Cluster: ids},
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
						LogOutput: io.Discard, Mode: mode, MaxTime: 600,
						CheckPayloadIsolation: true,
					}
					if crash {
						cfg.Failures = core.Schedule{{Node: ids[6], At: 4, Until: 30}}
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
