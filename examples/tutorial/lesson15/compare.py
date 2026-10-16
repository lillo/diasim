"""Lesson 15 of the tutorial (docs/tutorial/15-comparing-variants.md): the
paired comparison of the two retransmission intervals, from the runs that
main.go writes to results/lesson15.

    go run ./examples/tutorial/lesson15
    python examples/tutorial/lesson15/compare.py
"""

import pydiasim as ds

runs = ds.load("results/lesson15")
for measure in ["on_time", "latency_100", "messages"]:
    print(f"## {measure}, retry=4 (a) against retry=11 (b)")
    print(ds.compare(runs, measure, "retry", 4, 11).to_string(), "\n")
