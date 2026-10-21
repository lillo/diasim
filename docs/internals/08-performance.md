# 8. Performance

A run is sequential: its cost is the cost of one event times the number of
events, plus the memory of everything alive at the peak. This chapter says
where time and memory go, which choices were made for scale and why, and how
to measure a change.

## Reference numbers

Naive flooding on a random graph of average degree 8, trace discarded, on an
8-core laptop (`go run ./cmd/benchmark -only flood/random/<n>`):

| Nodes | Events | Run | Peak memory (RSS) |
|---|---|---|---|
| 10⁵ | 0.8 M | 0.85 s | 0.23 GB |
| 10⁶ | 8 M | 11 s | 2.1 GB |

Writing the trace of the 10⁶ run to disk (23 M records, 3.9 GB of JSON
Lines) adds about 10 s; with gzip, 190 MB and about 20 s.

## Where memory goes

At the peak of the 10⁶ flooding, about 4 million messages are in flight at
the same instant: **messages in flight dominate**. Each costs about 220
bytes: a queue entry (40 B, the ordering key by value and a pointer), a
message event with its `Message` in one allocation (128 B), and the payload.
Each node costs about 900 bytes at the end of the run (the `Node` struct,
its variables, its link counters, its outputs). The name table and the
topology are a few hundred MB together.

The structures that matter, and their sizes: `event` 64 B, `messageEvent`
128 B, `Message` 64 B, `queued` 40 B, `Node` about 320 B. A change that
grows one of them is paid millions of times: check with
`unsafe.Sizeof` in a throwaway test.

## Choices made for scale

Each of these was kept because it gained more than 5% in an interleaved
benchmark, and uses only standard techniques:

- **Integer node IDs** with a name table, instead of string IDs: no string
  hashing on the hot path, nodes in a slice indexed by ID.
- **Neighbours by index** (`TopologyReader.Degree`, `Neighbor`): reading a
  neighbour allocates nothing, and a full mesh is computed, not stored
  (`topology.FullMesh`).
- **The ordering key by value in the heap** (`queued`): comparisons read
  contiguous memory.
- **Small events**: rare fields in `eventExtra`; a message and its event in
  one allocation.
- **Variables on slots**: a node's state is a short list of
  `(slot, value)` instead of a map keyed by name; link counters and the
  record of `Once` outputs are short lists too.
- **Reused buffers**: one action buffer per batch and one result slice per
  run, instead of new ones per event. This removed more than half of the
  allocations and lowered the 10⁶ peak from 3.8 to 2.1 GB, because the
  garbage of temporary buffers made the heap grow between collections.
- **A JSON encoder without reflection** for traces written to disk.

## Choices rejected, and why

- **An object pool for events or messages.** It would not reduce the memory
  alive at the peak (messages in flight are alive), and a pointer kept by
  mistake after recycling would corrupt a run silently.
- **Hash-consing payloads.** The payload is already shared by all the
  receivers of a `Broadcast`; the envelope of each message is unique.
- **A fast path skipping records nobody reads.** −8% on average, but
  significant in one scenario out of nine.
- **A hand-written heap or a bucket queue.** `container/heap` with the key
  by value is fast enough, and a reader knows it.

## Measuring a change

Two tools, both in the repository:

- **`internal/bench`**: Go benchmarks of nine scenarios (flooding on ring,
  random graph and mesh; Bracha and Raft on a mesh), reporting time,
  allocations, events per run and nanoseconds per event.
- **`cmd/benchmark`**: sweeps sizes up to 10⁶ in a child process per run,
  so that the peak memory (RSS) is the run's own; `-only
  algorithm/topology/n` runs one scenario, with `-cpuprofile`,
  `-memprofile` or `-trace` to profile it.

The procedure that gives trustworthy numbers on a laptop, where noise
between runs is easily ±10%:

```bash
git worktree add ../base <commit before the change>
(cd ../base && go test -c -o /tmp/base.test ./internal/bench)
go test -c -o /tmp/new.test ./internal/bench
for i in $(seq 10); do               # interleaved: base and new alternate
  /tmp/base.test -test.run '^$' -test.bench . -test.count 1 >> base.txt
  /tmp/new.test  -test.run '^$' -test.bench . -test.count 1 >> new.txt
done
benchstat base.txt new.txt
```

Alternating the two versions spreads the machine's drift over both. Keep a
change only if benchstat shows it significant and above 5%; counts of
allocations (`-benchmem`) are deterministic and can be compared on any
machine. Check that the number of events per run is unchanged: a different
count means the change altered the execution, not just its cost.
