package core

import (
	"errors"
	"fmt"
)

// ErrConfig is the error a configuration that cannot run wraps (see
// SimConfig.Validate): errors.Is(err, core.ErrConfig).
var ErrConfig = errors.New("core: invalid configuration")

// Validate reports what makes the configuration impossible to run: no
// nodes, topology or algorithm; links or outages that name nodes that are
// not in Nodes; a replay of a run with other nodes; Byzantine nodes that do
// not exist; negative limits. The error wraps ErrConfig and lists every
// problem found. New panics with it: a tool that builds configurations from
// input (a campaign, a file) calls Validate first and reports the error.
func (cfg SimConfig) Validate() error {
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	nodes := cfg.Nodes
	if nodes.Len() == 0 {
		bad("no nodes (SimConfig.Nodes)")
	}
	if cfg.Algorithm == nil {
		bad("no algorithm (SimConfig.Algorithm)")
	}
	if cfg.Topology == nil {
		bad("no topology (SimConfig.Topology)")
	} else {
		for _, id := range nodes.All() {
			for i := range cfg.Topology.Degree(id) {
				if nb := cfg.Topology.Neighbor(id, i); !nodes.Has(nb) {
					bad("topology: %s has a link to node %d, which is not in Nodes", nodes.Name(id), nb)
					break
				}
			}
		}
	}
	switch f := cfg.Failures.(type) {
	case Schedule:
		errs = append(errs, checkOutages(nodes, f)...)
	case *FailureConfig:
		for _, r := range []struct {
			name string
			v    float64
		}{{"NodeFailureRate", f.NodeFailureRate}, {"LinkFailureRate", f.LinkFailureRate}} {
			if !(r.v >= 0 && r.v <= 1) {
				bad("FailureConfig.%s %v is not in [0, 1]", r.name, r.v)
			}
		}
	}
	if b := cfg.Byzantine; b != nil {
		for _, id := range b.FixedByzantineNodes {
			if !nodes.Has(id) {
				bad("Byzantine node %d is not in Nodes", id)
			}
		}
		if b.ByzantineNodeRate < 0 || b.ByzantineNodeRate > 1 {
			bad("ByzantineNodeRate %.2f is not in [0, 1]", b.ByzantineNodeRate)
		}
		if b.Adversary == nil && (len(b.FixedByzantineNodes) > 0 || b.ByzantineNodeRate > 0) {
			bad("Byzantine nodes without an Adversary (ByzantineConfig.Adversary): nothing would run them")
		}
	}
	if cfg.Replay != nil && !cfg.Replay.Nodes.Equal(nodes) {
		bad("Replay records a run with other nodes (names or order differ)")
	}
	if cfg.Replay != nil && cfg.Byzantine != nil && cfg.Byzantine.Adversary != nil {
		bad("Replay with an adversary: its choices are not in the decision record, so the replay would be another execution")
	}
	if cfg.MaxTime < 0 {
		bad("MaxTime %d is negative", cfg.MaxTime)
	}
	if cfg.BatchSize < 0 {
		bad("BatchSize %d is negative", cfg.BatchSize)
	}
	return configError(errs)
}

// configError joins the problems of a configuration into an error that
// wraps ErrConfig (nil if there are none).
func configError(errs []error) error {
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrConfig, errors.Join(errs...))
}

// checkOutages reports the outages that cannot be scheduled: without a
// node or a link, ending before they start, or naming nodes not in Nodes.
func checkOutages(nodes Nodes, outages []Outage) []error {
	var errs []error
	for _, o := range outages {
		switch {
		case o.check() != nil:
			errs = append(errs, o.check())
		case o.Link == nil && !nodes.Has(o.Node):
			errs = append(errs, fmt.Errorf("outage of node %d, which is not in Nodes", o.Node))
		case o.Link != nil && (!nodes.Has(o.Link.From) || !nodes.Has(o.Link.To)):
			errs = append(errs, fmt.Errorf("outage of link %d→%d, whose ends are not both in Nodes", o.Link.From, o.Link.To))
		}
	}
	return errs
}
