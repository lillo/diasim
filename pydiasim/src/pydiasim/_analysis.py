"""The common analyses of a campaign, on the DataFrame of load().

Every function groups the runs by scenario or by a group of scenarios. By
default the groups are given by the parameters of the campaign
(runs.attrs["parameters"], set by load) except the ones the analysis is
about; `by` gives them explicitly.
"""

import pandas as pd
from scipy.stats import wilcoxon
from statsmodels.stats.contingency_tables import mcnemar
from statsmodels.stats.proportion import proportion_confint


def proportions(runs, measure, by=None, confidence=None):
    """The fraction of the runs where a yes/no measure held, by scenario,
    with its Wilson interval.

    Returns a DataFrame indexed by the groups, with the columns successes,
    runs, p (the fraction), lo and hi (the interval). The runs where the
    measure does not apply (NaN) are left out.
    """
    by = _by(runs, by, ())
    confidence = _confidence(runs, confidence)
    data = runs.dropna(subset=[measure])
    rows = []
    for key, group in _groups(data, by):
        successes, n = int((group[measure] == 1).sum()), len(group)
        p = successes / n
        lo, hi = proportion_confint(successes, n, alpha=1 - confidence, method="wilson")
        # At 0 and 1 the interval reaches the fraction; floating point can
        # leave it a rounding error short (0.9999999999999999 for 1).
        lo, hi = min(lo, p), max(hi, p)
        rows.append({**key, "successes": successes, "runs": n, "p": p, "lo": lo, "hi": hi})
    return _frame(rows, by, ["successes", "runs", "p", "lo", "hi"])


def threshold(runs, measure, over, level, by=None, confidence=None):
    """The threshold f* of a yes/no measure along an integer parameter.

    f* is the largest value of `over` such that, at that value and at
    every smaller one, the lower end of the Wilson interval of the measure
    is at least `level`. With level 0.5, f* is where the property stops
    holding in most runs, comparable with a theoretical threshold (their
    difference, the gap, is a reason to look closer, not a proof of
    correctness); with level 0.95, up to where it holds reliably.

    Returns a DataFrame indexed by the groups (the other parameters), with
    the columns fstar (missing when the property fails already at the
    smallest value) and largest (the largest value of `over` that was run:
    when fstar equals it, the threshold is at least that). Values where the
    measure never applies are skipped; groups where it never applies with
    `over` > 0 are left out.
    """
    by = _by(runs, by, (over,))
    table = proportions(runs, measure, by + [over], confidence).reset_index()
    rows = []
    for key, group in _groups(table, by):
        group = group.sort_values(over)
        if not (group[over] > 0).any():
            continue
        fstar = None
        for value, lo in zip(group[over], group["lo"], strict=True):
            if lo < level:
                break
            fstar = value
        rows.append({**key, "fstar": fstar, "largest": group[over].max()})
    result = _frame(rows, by, ["fstar", "largest"])
    result["fstar"] = result["fstar"].astype("Int64")
    return result


def coverage(runs, measure, over, by=None, confidence=None):
    """The coverage of a yes/no measure: the fraction of the runs with
    faults (`over` > 0) where it held, pooling every value of `over` above
    0, with its Wilson interval.

    Returns a DataFrame like proportions, indexed by the groups (the other
    parameters).
    """
    by = _by(runs, by, (over,))
    confidence = _confidence(runs, confidence)
    return proportions(runs[runs[over] > 0], measure, by, confidence)


def pairs(runs, measure, parameter, a, b, by=None):
    """The runs of two values a and b of a parameter, paired by replica.

    The replica r of two scenarios uses the same random choices, so the two
    runs of a pair differ only because of the parameter. Returns a
    DataFrame with the groups (the other parameters), the replica, and the
    columns a and b: the measure in the two runs of the pair. Pairs where
    the measure does not apply to one of the runs are left out.
    """
    by = _by(runs, by, (parameter,))
    keys = by + ["replica"]
    left = runs.loc[runs[parameter] == a, keys + [measure]].rename(columns={measure: "a"})
    right = runs.loc[runs[parameter] == b, keys + [measure]].rename(columns={measure: "b"})
    if left.duplicated(keys).any() or right.duplicated(keys).any():
        raise ValueError(f"the groups {by} and the replica do not identify the runs of {parameter} = {a} "
                         f"and {b}: pass in `by` every other parameter that varies")
    return left.merge(right, on=keys, validate="one_to_one").dropna(subset=["a", "b"]).reset_index(drop=True)


def compare(runs, measure, parameter, a, b, by=None, kind=None):
    """The paired comparison of two values a and b of a parameter.

    For a yes/no measure: McNemar's exact test on the pairs where only one
    of the two runs satisfies the measure (columns pairs, only_a, only_b,
    p). For a number: Wilcoxon's signed-rank test on the differences a - b
    (columns pairs, a_higher, b_higher, p); a censored time counts as the
    end of its run. The kind of the measure comes from the campaign; `kind`
    ("proportion" or any other) overrides it.

    Returns a DataFrame indexed by the groups (the other parameters).
    """
    by = _by(runs, by, (parameter,))
    kind = kind or runs.attrs.get("measures", {}).get(measure)
    rows = []
    for key, group in _groups(pairs(runs, measure, parameter, a, b, by), by):
        if kind == "proportion":
            x, y = group["a"] == 1, group["b"] == 1
            both, only_a, only_b, neither = (x & y).sum(), (x & ~y).sum(), (~x & y).sum(), (~x & ~y).sum()
            p = mcnemar([[both, only_a], [only_b, neither]], exact=True).pvalue
            rows.append({**key, "pairs": len(group), "only_a": int(only_a), "only_b": int(only_b), "p": p})
        else:
            d = group["a"] - group["b"]
            p = wilcoxon(d).pvalue if (d != 0).any() else 1.0
            rows.append({**key, "pairs": len(group), "a_higher": int((d > 0).sum()),
                         "b_higher": int((d < 0).sum()), "p": p})
    columns = ["pairs", "only_a", "only_b", "p"] if kind == "proportion" else ["pairs", "a_higher", "b_higher", "p"]
    return _frame(rows, by, columns)


def _by(runs, by, exclude):
    if by is not None:
        return list(by)
    if "parameters" not in runs.attrs:
        raise ValueError("pass `by`: the DataFrame does not say the parameters of its campaign "
                         "(attrs['parameters'], set by pydiasim.load)")
    return [p for p in runs.attrs["parameters"] if p not in exclude]


def _confidence(runs, confidence):
    return confidence or runs.attrs.get("confidence", 0.95)


def _groups(data, by):
    """The groups of data by the columns by, in order of appearance, with
    their key as a dict; a single group when by is empty."""
    if not by:
        yield {}, data
        return
    for key, group in data.groupby(by, sort=False):
        yield dict(zip(by, key, strict=True)), group


def _frame(rows, by, columns):
    result = pd.DataFrame(rows, columns=by + columns)
    return result.set_index(by) if by else result
