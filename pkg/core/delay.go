package core

// DelayModel decides the transmission delay of each message.
type DelayModel interface {
	// Delay returns the delay of a message from one node to another; a
	// delay below 1 counts as 1.
	Delay(from, to NodeID, payload any) int64
}

// RandomDelay is a delay model that draws every delay at random. The
// simulator calls RandomDelay with the sending node's own delay stream, so
// that the delays do not depend on what other components draw.
type RandomDelay interface {
	DelayModel
	// RandomDelay returns the delay of a message, drawn from rng; the
	// simulator calls it instead of Delay.
	RandomDelay(rng *Rand, from, to NodeID, payload any) int64
}

// FixedDelay picks a single value uniformly at random from [Min, Max] at the
// start of each run, and applies that same value to every message.
type FixedDelay struct {
	// Min and Max bound the delay (Max <= Min: always Min).
	Min, Max int64
	value    int64 // resolved by the simulator at the start of the run
}

// resolve picks the fixed value. Called by the simulator in New.
func (f *FixedDelay) resolve(rng *Rand) {
	if f.Max <= f.Min {
		f.value = f.Min
	} else {
		f.value = f.Min + rng.Int64N(f.Max-f.Min+1)
	}
}

// Delay returns the value picked for the run.
func (f *FixedDelay) Delay(_, _ NodeID, _ any) int64 { return f.value }

// PerLinkDelay assigns an independently chosen pseudo-random delay to each
// directed link (from, to), drawn uniformly from [Min, Max] using the
// simulator seed. The same delay is used for all messages on that link
// throughout the simulation.
type PerLinkDelay struct {
	// Min and Max bound the delays (Max <= Min: always Min).
	Min, Max int64
	delays   map[[2]NodeID]int64 // assigned once by the simulator via resolve()
}

func (p *PerLinkDelay) resolve(topo TopologyReader, nodes []NodeID, rng *Rand) {
	p.delays = make(map[[2]NodeID]int64)
	for _, from := range nodes {
		for to := range neighbors(topo, from) {
			var d int64
			if p.Max <= p.Min {
				d = p.Min
			} else {
				d = p.Min + rng.Int64N(p.Max-p.Min+1)
			}
			p.delays[[2]NodeID{from, to}] = d
		}
	}
}

// Delay returns the delay assigned to the link from→to.
func (p *PerLinkDelay) Delay(from, to NodeID, _ any) int64 {
	return p.delays[[2]NodeID{from, to}]
}

// SeededDelay draws a fresh delay, uniformly in [Min, Max], for every
// message, from the sender's delay stream: reproducible from the seed.
type SeededDelay struct {
	// Min and Max bound the delays (Max <= Min: always Min).
	Min, Max int64
}

// Delay returns Min; the simulator calls RandomDelay.
func (sd *SeededDelay) Delay(_, _ NodeID, _ any) int64 { return sd.Min }

// RandomDelay implements RandomDelay.
func (sd *SeededDelay) RandomDelay(rng *Rand, _, _ NodeID, _ any) int64 {
	if sd.Max <= sd.Min {
		return sd.Min
	}
	return sd.Min + rng.Int64N(sd.Max-sd.Min+1)
}
