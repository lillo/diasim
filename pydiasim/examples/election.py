"""The analysis of the reference election campaign (go run ./cmd/election).

    python pydiasim/examples/election.py [results/election-quick]

success is a liveness measure: the goal of each algorithm (the election for
Bully, the replication of the values for Raft) was reached within the
horizon. It says nothing about safety, measured apart by safe (the committed
logs of the correct nodes are consistent): read the two together. Two
thresholds of success: where it collapses (0.5, comparable with the theory)
and up to where it holds reliably within the horizon (0.95: near the quorum
limit Raft is slower, and runs cut by the horizon count as failures).
"""

import sys

import pandas as pd

import pydiasim as ds

runs = ds.load(sys.argv[1] if len(sys.argv) > 1 else "results/election-quick")
pd.set_option("display.width", 200)

for level in [0.5, 0.95]:
    t = ds.threshold(runs, "success", over="f", level=level).reset_index()
    # Raft tolerates (n - 1) / 2 crashes; no theoretical threshold otherwise.
    raft_crash = (t["failure"] == "crash_permanent") & (t["algorithm"] != "bully")
    t["theory"] = ((t["n"] - 1) // 2).where(raft_crash).astype("Int64")
    t["gap"] = t["fstar"] - t["theory"]
    print(f"## Threshold of success at {level}\n")
    print(t.to_string(index=False), "\n")

for measure in ["success", "safe"]:
    print(f"## Coverage of {measure}\n")
    print(ds.coverage(runs, measure, over="f").round(3).to_string(), "\n")

print("## Raft with Pre-Vote and CheckQuorum (a) against plain Raft (b)\n")
print(ds.compare(runs, "success", "algorithm", "raft_pvcq", "raft").to_string())
