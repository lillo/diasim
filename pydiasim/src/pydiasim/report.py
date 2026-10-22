"""The report of a campaign: tables and figures from its runs.

    python -m pydiasim.report results/broadcast-quick
    python -m pydiasim.report results/election --compare algorithm:raft_pvcq:raft

writes, in <directory>/report (or --out):

  - report.md: the campaign, then one section per measure, with its table
    by scenario and, when the campaign has an integer parameter of faults
    (--over, "f" by default), its figures against that parameter, its
    threshold (--level) and its coverage; then the paired comparisons
    asked with --compare;
  - for every figure, a PNG (shown in report.md), a PDF (for a paper) and
    a CSV of the plotted numbers (for pgfplots: \\addplot table).

A figure has the parameter `over` on the x axis and one line per value of
the parameter `series` (the first string parameter by default); every
other parameter makes one figure per value. The statistics are those of
the campaign summary: Wilson intervals for proportions, the mean with a t
interval for values and counts, the Kaplan–Meier median for times.

It needs matplotlib: pip install -e "./pydiasim[plots]".
"""

import argparse
from pathlib import Path

import pandas as pd
from statsmodels.duration.survfunc import SurvfuncRight
from statsmodels.stats.weightstats import DescrStatsW

from ._analysis import _groups, compare, coverage, proportions, threshold
from ._load import load


def summary(runs, measure, by=None):
    """The statistic of a measure by scenario, as in the campaign summary:
    for a proportion, as proportions(); for a value or a count, the runs,
    the mean and its t interval (lo, hi); for a time, the runs, the events
    observed and the Kaplan–Meier median, the first time at which the
    survival is at most 0.5 (NaN when it never falls that low by the end of
    the observations)."""
    kind = runs.attrs["measures"][measure]
    if kind == "proportion":
        return proportions(runs, measure, by)
    by = list(by) if by is not None else runs.attrs["parameters"]
    confidence = runs.attrs.get("confidence", 0.95)
    data = runs.dropna(subset=[measure])
    rows = []
    for key, group in _groups(data, by):
        x = group[measure].to_numpy(dtype=float)
        if kind == "time":
            observed = ~group[measure + "_censored"].to_numpy(dtype=bool)
            # The median of the Kaplan–Meier curve as in the campaign
            # summary: the first time at which the survival is at most 0.5.
            sf = SurvfuncRight(x, observed.astype(int))
            reached = sf.surv_prob <= 0.5 + 1e-9
            median = sf.surv_times[reached.argmax()] if reached.any() else float("nan")
            rows.append({**key, "runs": len(x), "events": int(observed.sum()), "median": median})
        else:
            lo, hi = DescrStatsW(x).tconfint_mean(1 - confidence) if len(x) > 1 else (x[0], x[0])
            rows.append({**key, "runs": len(x), "mean": x.mean(), "lo": lo, "hi": hi})
    columns = ["runs", "events", "median"] if kind == "time" else ["runs", "mean", "lo", "hi"]
    result = pd.DataFrame(rows, columns=by + columns)
    return result.set_index(by) if by else result


def report(directory, out=None, over=None, series=None, level=0.5, comparisons=()):
    """Write the report of the campaign in directory (see the module
    documentation) and return the path of report.md.

    over is the integer parameter of the figures, thresholds and coverage
    ("f" when the campaign has it; None for none); series the parameter
    whose values are the lines of a figure; comparisons a list of
    (parameter, a, b) to compare in pairs, on every measure."""
    import matplotlib

    matplotlib.use("Agg")
    import matplotlib.pyplot as plt

    runs = load(directory)
    out = Path(out) if out is not None else Path(directory) / "report"
    out.mkdir(parents=True, exist_ok=True)
    campaign = runs.attrs["campaign"]
    parameters = runs.attrs["parameters"]
    if over is None and "f" in parameters and pd.api.types.is_integer_dtype(runs["f"]):
        over = "f"
    if series is None:
        series = next((p for p in parameters if p != over and pd.api.types.is_string_dtype(runs[p])), None)
    facets = [p for p in parameters if p not in (over, series)]

    md = [f"# {campaign['name']}", ""]
    md.append(f"{len(runs)} runs, {runs.groupby(parameters).ngroups if parameters else 1} scenarios, seed {campaign['seed']}, "
              f"confidence {runs.attrs['confidence']:.0%}" + (f", commit `{campaign['commit']}`" if campaign.get("commit") else "") + ".")
    md.append("")
    md.append("| Parameter | Values |")
    md.append("|---|---|")
    for p in campaign["parameters"]:
        md.append(f"| {p['name']} | {', '.join(str(v) for v in p['values'])} |")
    md.append("")

    for measure, kind in runs.attrs["measures"].items():
        if runs[measure].isna().all():
            continue
        md += [f"## {measure} ({kind})", ""]
        table = summary(runs, measure)
        if over is not None:
            for key, figure in _figures(plt, table.reset_index(), measure, kind, over, series, facets, out):
                title = ", ".join(f"{k}={v}" for k, v in key.items()) or measure
                md += [f"![{measure}: {title}]({figure.name})", ""]
            if kind == "proportion":
                t = threshold(runs, measure, over=over, level=level)
                if not t.empty:
                    md += [f"Threshold of {measure} at the level {level} (`largest` is the largest {over} run):", ""]
                    md += _markdown(t.reset_index()) + [""]
                c = coverage(runs, measure, over=over)
                if not c.empty:
                    md += [f"Coverage of {measure}: the runs with {over} > 0, pooled:", ""]
                    md += _markdown(c.reset_index()) + [""]
        md += ["By scenario:", ""] + _markdown(table.reset_index()) + [""]

    for parameter, a, b in comparisons:
        md += [f"## {parameter}: {a} (a) against {b} (b), in pairs", ""]
        for measure in runs.attrs["measures"]:
            if runs[measure].isna().all():
                continue
            md += [f"{measure}:", ""] + _markdown(compare(runs, measure, parameter, a, b).reset_index()) + [""]

    path = out / "report.md"
    path.write_text("\n".join(md))
    return path


def _figures(plt, table, measure, kind, over, series, facets, out):
    """One figure per value of the facets: the measure against over, one
    line per value of series. Yields the facet and the PNG of each."""
    y, lo, hi = {"proportion": ("p", "lo", "hi"), "time": ("median", None, None)}.get(kind, ("mean", "lo", "hi"))
    for key, facet in _groups(table, facets):
        fig, ax = plt.subplots(figsize=(6, 4))
        lines = _groups(facet, [series]) if series else [({}, facet)]
        for skey, line in lines:
            line = line.sort_values(over)
            label = str(skey.get(series, measure))
            ax.plot(line[over], line[y], marker="o", label=label)
            if lo is not None:
                ax.fill_between(line[over], line[lo], line[hi], alpha=0.2)
        ax.set_xlabel(over)
        ax.set_ylabel(measure if kind != "time" else f"{measure} (median)")
        ax.set_title(", ".join(f"{k}={v}" for k, v in key.items()))
        if series:
            ax.legend(title=series)
        name = "_".join([measure] + [f"{k}-{v}" for k, v in key.items()])
        fig.savefig(out / f"{name}.png", dpi=120, bbox_inches="tight")
        fig.savefig(out / f"{name}.pdf", bbox_inches="tight")
        plt.close(fig)
        facet.to_csv(out / f"{name}.csv", index=False)
        yield key, out / f"{name}.png"


def _markdown(table):
    """A DataFrame as a Markdown table, numbers with 4 significant digits."""
    def cell(v):
        if isinstance(v, float):
            return "" if pd.isna(v) else f"{v:.4g}"
        return "" if v is pd.NA else str(v)
    lines = ["| " + " | ".join(map(str, table.columns)) + " |", "|" + "---|" * len(table.columns)]
    for row in table.itertuples(index=False):
        lines.append("| " + " | ".join(cell(v) for v in row) + " |")
    return lines


def _value(text):
    """A value from the command line: an integer if it reads as one."""
    try:
        return int(text)
    except ValueError:
        return text


def main(argv=None):
    parser = argparse.ArgumentParser(prog="python -m pydiasim.report", description="Report of a DIASIM campaign.")
    parser.add_argument("directory", help="the results of the campaign (runs.jsonl, campaign.json)")
    parser.add_argument("--out", help="where to write the report (default: <directory>/report)")
    parser.add_argument("--over", help='the integer parameter of the figures, thresholds and coverage (default: "f")')
    parser.add_argument("--series", help="the parameter whose values are the lines of a figure")
    parser.add_argument("--level", type=float, default=0.5, help="the level of the thresholds (default 0.5)")
    parser.add_argument("--compare", action="append", default=[], metavar="PARAMETER:A:B",
                        help="compare two values of a parameter in pairs (repeatable)")
    args = parser.parse_args(argv)
    comparisons = []
    for c in args.compare:
        parts = c.split(":")
        if len(parts) != 3:
            parser.error(f"--compare {c}: want PARAMETER:A:B")
        comparisons.append((parts[0], _value(parts[1]), _value(parts[2])))
    path = report(args.directory, args.out, args.over, args.series, args.level, comparisons)
    print(f"Report written to {path}")


if __name__ == "__main__":
    main()
