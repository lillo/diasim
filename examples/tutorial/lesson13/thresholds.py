"""Lesson 13 of the tutorial (docs/tutorial/13-how-many-faults.md): the
thresholds of validity, from the runs that main.go writes to
results/lesson13.

    go run ./examples/tutorial/lesson13
    python examples/tutorial/lesson13/thresholds.py
"""

import pydiasim as ds

runs = ds.load("results/lesson13")
t = ds.threshold(runs, "validity", over="f", level=0.5).reset_index()

# Bracha's theoretical threshold is F = (n - 1) / 3; the floodings have none.
t["theory"] = ((t["n"] - 1) // 3).where(t["algorithm"] == "bracha").astype("Int64")
t["gap"] = t["fstar"] - t["theory"]
print(t.to_string(index=False))
