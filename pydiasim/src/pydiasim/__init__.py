"""Helpers to analyse the campaigns of the DIASIM simulator.

A campaign of DIASIM (package experiment, in Go) writes one JSON record per
run to runs.jsonl, and its declaration to campaign.json. pydiasim reads
them into a pandas DataFrame, and has a few helpers for the common
analyses; the statistics come from statsmodels and scipy.

    import pydiasim as ds

    runs = ds.load("results/my-campaign")          # one row per run
    ds.proportions(runs, "validity")               # by scenario, Wilson interval
    ds.threshold(runs, "validity", over="f", level=0.5)
    ds.coverage(runs, "agreement", over="f")
    ds.compare(runs, "on_time", "retry", 4, 11)    # paired: McNemar or Wilcoxon

Anything else is pandas on the DataFrame of load().
"""

from ._analysis import compare, coverage, pairs, proportions, threshold
from ._load import load

__version__ = "0.1.0"

__all__ = ["load", "proportions", "threshold", "coverage", "pairs", "compare"]
