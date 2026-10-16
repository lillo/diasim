// Package faults has small helpers that build the failures of a run as
// values of package core, for the common cases:
//
//	cfg.Failures = faults.Crash(ids[len(ids)-f:], 1)        // the last f nodes crash at t=1
//	cfg.Failures = faults.CrashRecover([]core.NodeID{"N2"}, 1, 10)
//
// The result is a core.Schedule: a list of outages, which can be extended
// with append or written directly. The other faults are set directly in
// core.SimConfig: Byzantine nodes and their adversary (Byzantine), message
// losses (Loss), random crashes and link failures (Failures, with a
// core.FailureConfig), the threat model (Threat).
package faults

import "github.com/lillo/diasim/pkg/core"

// Crash makes the nodes crash permanently at time at.
func Crash(nodes []core.NodeID, at int64) core.Schedule {
	return CrashRecover(nodes, at, 0)
}

// CrashRecover makes the nodes crash at time at and recover (clean restart)
// at time back (0: never).
func CrashRecover(nodes []core.NodeID, at, back int64) core.Schedule {
	s := core.Schedule{}
	for _, id := range nodes {
		s = append(s, core.Outage{Node: id, At: at, Until: back})
	}
	return s
}
