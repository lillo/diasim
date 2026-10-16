# pydiasim

Helpers to analyse the campaigns of DIASIM with pandas.

A DIASIM campaign (package `experiment`, in Go) runs the simulator many
times and writes, in its output directory, `runs.jsonl` (one JSON record
per run, with what every measure observed) and `campaign.json` (the
declaration of the campaign). pydiasim reads them into a pandas DataFrame,
one row per run, and has a few helpers for the analyses that come back in
every campaign. The statistics come from statsmodels and scipy; pydiasim
only reads the files of DIASIM and groups the runs.

## Installing

From the root of the repository, in a virtual environment:

```bash
python3 -m venv .venv
. .venv/bin/activate
pip install -e ./pydiasim
```

With [uv](https://docs.astral.sh/uv/), `uv sync` in `pydiasim/` installs the
exact versions of `uv.lock`. Optional extras add libraries that pydiasim
does not use itself but that are often needed with it:

| Extra | Adds | For |
|---|---|---|
| `survival` | lifelines | Kaplan–Meier and other survival analyses of the time measures |
| `plots` | matplotlib | plots |
| `notebook` | JupyterLab, matplotlib | analysing campaigns in a notebook |

For example, `pip install -e "./pydiasim[survival,plots]"`.

## Use

```python
import pydiasim as ds

runs = ds.load("results/lesson15")
```

`load` returns a DataFrame with one row per run. Its columns are the
parameters of the campaign, the fields of the run (`replica`,
`replication`, `seed`, `steps`, `end`, `end_reason`) and one column per
measure:

- a yes/no measure is 1.0 or 0.0;
- a value or a count is its number;
- a time is the time of the event, or the end of the run when the event did
  not happen; then `<name>_censored` is true;
- a measure that does not apply to a run is NaN.

The declaration of the campaign is in `runs.attrs`: the parameters, the
kind of each measure, and the confidence of the intervals.

| Function | What it gives |
|---|---|
| `proportions(runs, measure)` | the fraction of the runs where a yes/no measure held, by scenario, with its Wilson interval |
| `threshold(runs, measure, over="f", level=0.5)` | the threshold f\*: the largest value of `over` up to which the lower end of the interval stays at least `level` |
| `coverage(runs, measure, over="f")` | the fraction of the runs with faults (`over` > 0) where a yes/no measure held, with its Wilson interval |
| `pairs(runs, measure, "retry", 4, 11)` | the runs of two values of a parameter, paired by replica: same random choices, different value |
| `compare(runs, measure, "retry", 4, 11)` | the paired comparison: McNemar's exact test for a yes/no measure, Wilcoxon's signed-rank test for a number |

Each function groups the runs by the parameters of the campaign, except the
ones it is about (`over`, or the compared parameter); `by=[...]` sets the
groups explicitly. The result is a DataFrame indexed by the groups.

Everything else is pandas, statsmodels or scipy on the DataFrame of `load`.
For example, Kaplan–Meier of a time measure with lifelines:

```python
from lifelines import KaplanMeierFitter

crash = runs[(runs.failure == "crash") & (runs.retry == 4)]
km = KaplanMeierFitter().fit(crash.latency_100, event_observed=~crash.latency_100_censored)
```

The examples in `examples/` analyse the reference campaigns of DIASIM
(`go run ./cmd/broadcast`, `go run ./cmd/election`).

## The report of a campaign

```bash
pip install -e "./pydiasim[plots]"
python -m pydiasim.report results/lesson13
python -m pydiasim.report results/election --compare algorithm:raft_pvcq:raft
```

writes `report.md` in `<directory>/report` (or `--out`): the campaign and
its parameters, then one section per measure with its statistic by
scenario. When the campaign has an integer parameter of faults (`--over`,
`f` by default), each measure also gets figures against it, its threshold
(`--level`, 0.5 by default) and its coverage. `--compare PARAMETER:A:B`
adds the paired comparison of two values on every measure.

A figure has `over` on the x axis and one line per value of `--series`
(the first text parameter by default); every other parameter makes one
figure per value. Each figure is written three times: a PNG, shown in
`report.md`; a PDF, for a paper; a CSV of the plotted numbers, for
pgfplots (`\addplot table`).

The statistics are those of the summary that DIASIM prints: Wilson
intervals for proportions, the mean with its t interval for values and
counts, and for times the Kaplan–Meier median (statsmodels), taken as the
first time at which the survival is at most 0.5. `pydiasim.report.summary`
gives them as a DataFrame.

## In a notebook

pydiasim works in Jupyter like any other package: the DataFrames it returns
are shown as tables. Install the `notebook` extra in the same virtual
environment, and start JupyterLab from the root of the repository:

```bash
. .venv/bin/activate
pip install -e "./pydiasim[notebook]"
jupyter lab
```

In VS Code, the `notebook` extra is enough as well (VS Code only needs the
`ipykernel` package that JupyterLab brings): open a `.ipynb` file and choose
`.venv` as its kernel.

A first notebook:

```python
import pydiasim as ds

runs = ds.load("results/lesson13")
p = ds.proportions(runs, "validity")
p
```

and a plot of validity against the number of faulty nodes, with the
intervals, one line per algorithm and kind of failure:

```python
import matplotlib.pyplot as plt

fig, ax = plt.subplots()
for (algorithm, failure), g in p.reset_index().groupby(["algorithm", "failure"]):
    ax.errorbar(g["f"], g["p"], yerr=[g["p"] - g["lo"], g["hi"] - g["p"]],
                marker="o", capsize=3, label=f"{algorithm}, {failure}")
ax.set_xlabel("f (faulty nodes)")
ax.set_ylabel("validity")
ax.legend()
```

Two things to know:

- **Paths are relative to the folder of the notebook.** `ds.load("results/lesson13")`
  works for a notebook in the root of the repository; elsewhere, give the
  path from the notebook (`"../../results/lesson13"`) or an absolute one.
- **The declaration of the campaign is kept in `runs.attrs`**, and some
  pandas operations (`merge`, `concat`) may drop it. pydiasim uses it to
  know the parameters of the campaign: if a function asks for `by` on a
  DataFrame you built, pass the groups explicitly (`by=["algorithm",
  "failure", "n"]`), or call it on the DataFrame of `load`.

## Tests

```bash
uv run pytest        # or, in the virtual environment: pytest pydiasim
```

`tests/data/lesson15` holds the runs of lesson 15 of the tutorial, written
by the Go campaign: the tests check that pydiasim gives the same intervals
as DIASIM.
