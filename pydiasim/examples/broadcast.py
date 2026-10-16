"""The analysis of the reference broadcast campaign (go run ./cmd/broadcast).

    python pydiasim/examples/broadcast.py [results/broadcast-quick]

The thresholds are on validity: beyond Bracha's F nobody delivers, so
agreement and totality hold vacuously and have no threshold. Two levels:
where validity collapses (0.5, comparable with the theory) and up to where
it holds reliably (0.95). Agreement and totality are summarised by their
coverage; the attacks of this campaign do not break them (the coordinated
SplitBrain adversary does, see pkg/adversary).
"""

import sys

import pandas as pd

import pydiasim as ds

runs = ds.load(sys.argv[1] if len(sys.argv) > 1 else "results/broadcast-quick")
pd.set_option("display.width", 200)

for level in [0.5, 0.95]:
    t = ds.threshold(runs, "validity", over="f", level=level).reset_index()
    # Bracha's theoretical threshold is F = (n - 1) / 3; the floodings have none.
    t["theory"] = ((t["n"] - 1) // 3).where(t["algorithm"] == "bracha").astype("Int64")
    t["gap"] = t["fstar"] - t["theory"]
    print(f"## Threshold of validity at {level}\n")
    print(t.to_string(index=False), "\n")

for measure in ["agreement", "totality"]:
    print(f"## Coverage of {measure}\n")
    print(ds.coverage(runs, measure, over="f").round(3).to_string(), "\n")
