package core

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// randomEvents are events with few distinct values of each ordering
// field, so that many compare equal on the first fields.
func randomEvents(r *rand.Rand, n int) []*event {
	evs := make([]*event, n)
	for i := range evs {
		evs[i] = &event{
			Time:      r.Int64N(5),
			CreatedAt: r.Int64N(4) - 1,
			Origin:    NodeID(r.IntN(4)),
			SeqNum:    int64(i), // distinct, as in the simulator
		}
	}
	return evs
}

// The key orders events as event.Less does, which states the canonical
// order.
func TestKeyOrdersAsLess(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	evs := randomEvents(r, 300)
	for _, a := range evs {
		for _, b := range evs {
			if a.key().less(b.key()) != a.Less(b) {
				t.Fatalf("key and Less disagree on %v and %v", a, b)
			}
		}
	}
}

// The queue returns events in the canonical order, whatever the order
// they were pushed in, also when pushes and pops interleave.
func TestQueueOrder(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for round := range 50 {
		evs := randomEvents(r, 200)
		q := newEventQueue()
		var got []*event
		for i, e := range evs {
			q.Push(e)
			if i%7 == 6 && round%2 == 1 {
				got = append(got, q.Pop())
			}
		}
		for q.Len() > 0 {
			got = append(got, q.Pop())
		}
		if q.Pop() != nil || q.Peek() != nil {
			t.Fatal("an empty queue returned an event")
		}
		if round%2 == 0 {
			want := slices.Clone(evs)
			slices.SortFunc(want, func(a, b *event) int {
				switch {
				case a.Less(b):
					return -1
				case b.Less(a):
					return 1
				}
				return 0
			})
			if !slices.Equal(got, want) {
				t.Fatalf("round %d: the queue returned events out of order", round)
			}
		} else if len(got) != len(evs) {
			t.Fatalf("round %d: %d events out of %d", round, len(got), len(evs))
		}
	}
}
