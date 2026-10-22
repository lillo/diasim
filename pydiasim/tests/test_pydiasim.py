import csv
import json
from pathlib import Path

import pytest

import pydiasim as ds

DATA = Path(__file__).parent / "data"


def write_campaign(directory, parameters, measures, runs, confidence=None):
    """Write campaign.json and runs.jsonl as package experiment does."""
    replications = {"min": 1}
    if confidence:
        replications["confidence"] = confidence
    campaign = {
        "name": "test",
        "seed": 1,
        "parameters": [{"name": name, "values": values} for name, values in parameters.items()],
        "measures": [{"name": name, "kind": kind} for name, kind in measures.items()],
        "replications": replications,
    }
    (directory / "campaign.json").write_text(json.dumps(campaign))
    with open(directory / "runs.jsonl", "w") as f:
        for run in runs:
            f.write(json.dumps(run) + "\n")


def record(scenario, replica, observations):
    return {"scenario": scenario, "replica": replica, "seed": 1, "replication": replica,
            "steps": 10, "end": 20, "measures": observations}


# ── The runs of lesson 15, written by the Go campaign ────────────────────────


@pytest.fixture(scope="module")
def lesson15():
    return ds.load(DATA / "lesson15")


def test_load(lesson15):
    assert len(lesson15) == 800
    assert list(lesson15.columns) == [
        "failure", "n", "retry", "replica", "replication", "seed", "steps", "end", "end_reason",
        "validity", "latency_100", "latency_100_censored", "on_time", "messages",
    ]
    assert lesson15.attrs["parameters"] == ["failure", "n", "retry"]
    assert lesson15.attrs["measures"]["latency_100"] == "time"
    assert lesson15.attrs["confidence"] == 0.95


def test_proportions_match_go(lesson15):
    """The Wilson intervals are the ones the Go campaign computed."""
    got = ds.proportions(lesson15, "on_time")
    with open(DATA / "lesson15" / "summary.csv") as f:
        for row in csv.DictReader(f):
            cell = got.loc[(row["failure"], int(row["n"]), int(row["retry"]))]
            assert cell["runs"] == int(row["on_time_n"])
            assert cell["p"] == pytest.approx(float(row["on_time"]), abs=1e-4)
            assert cell["lo"] == pytest.approx(float(row["on_time_lo"]), abs=1e-4)
            assert cell["hi"] == pytest.approx(float(row["on_time_hi"]), abs=1e-4)


def test_compare_proportion(lesson15):
    got = ds.compare(lesson15, "on_time", "retry", 4, 11).loc[("crash", 12)]
    assert (got["pairs"], got["only_a"], got["only_b"]) == (200, 15, 1)
    assert got["p"] == pytest.approx(0.000518798828125)


def test_compare_number(lesson15):
    got = ds.compare(lesson15, "messages", "retry", 4, 11)
    assert list(got["a_higher"]) == [200, 200]
    assert all(got["p"] < 1e-30)


def test_pairs(lesson15):
    got = ds.pairs(lesson15, "on_time", "retry", 4, 11)
    crash = got[got["failure"] == "crash"]
    assert len(crash) == 200
    assert list(crash.head(3)["a"]) == [0, 0, 1]
    assert list(crash.head(3)["b"]) == [0, 0, 0]


# ── Synthetic campaigns ──────────────────────────────────────────────────────


@pytest.fixture
def variants(tmp_path):
    """strong holds up to f = 4, weak up to f = 2 and then in half of the
    runs; strong costs 10, weak 5."""
    runs = []
    for variant in ["strong", "weak"]:
        for f in range(7):
            for r in range(100):
                ok = f <= 4 if variant == "strong" else (f <= 2 or r % 2 == 0)
                cost = 10 if variant == "strong" else 5
                runs.append(record({"variant": variant, "f": f}, r, {"ok": {"v": int(ok)}, "cost": {"v": cost}}))
    write_campaign(tmp_path, {"variant": ["strong", "weak"], "f": list(range(7))},
                   {"ok": "proportion", "cost": "value"}, runs)
    return ds.load(tmp_path)


def test_threshold(variants):
    got = ds.threshold(variants, "ok", over="f", level=0.95)
    assert got.loc["strong", "fstar"] == 4
    assert got.loc["weak", "fstar"] == 2
    assert list(got["largest"]) == [6, 6]


def test_threshold_undefined(variants):
    got = ds.threshold(variants[variants["f"] > 0], "ok", over="f", level=0.95, by=["variant"])
    assert got.loc["strong", "fstar"] == 4
    weak = variants[(variants["variant"] == "weak") & (variants["f"] >= 3)]
    assert ds.threshold(weak, "ok", over="f", level=0.95, by=[])["fstar"].isna().all()


def test_coverage(variants):
    got = ds.coverage(variants, "ok", over="f")
    for variant in ["strong", "weak"]:
        cell = got.loc[variant]
        assert (cell["successes"], cell["runs"]) == (400, 600)
        assert (round(cell["p"], 3), round(cell["lo"], 3), round(cell["hi"], 3)) == (0.667, 0.628, 0.703)


def test_compare_variants(variants):
    ok = ds.compare(variants, "ok", "variant", "strong", "weak").loc[5]
    assert (ok["only_a"], ok["only_b"]) == (0, 50)
    cost = ds.compare(variants, "cost", "variant", "strong", "weak").loc[0]
    assert (cost["a_higher"], cost["b_higher"]) == (100, 0)


def test_interval_reaches_0_and_1(tmp_path):
    """At 0 and 1 the interval reaches the fraction exactly: with 7 runs,
    statsmodels alone gives 0.9999999999999999 as the upper end of 7/7."""
    runs = [record({"x": x}, r, {"ok": {"v": x}}) for x in [0, 1] for r in range(7)]
    write_campaign(tmp_path, {"x": [0, 1]}, {"ok": "proportion"}, runs)
    got = ds.proportions(ds.load(tmp_path), "ok")
    assert (got.loc[0, "lo"], got.loc[1, "hi"]) == (0, 1)


def test_not_applicable(tmp_path):
    """Missing observations are NaN, are left out of the proportions, and a
    threshold skips the values where its measure does not apply."""
    runs = []
    for f in range(5):
        for r in range(20):
            obs = {
                "gappy": {"v": 1} if f != 2 else {"v": 0, "missing": True},
                "faultless": {"v": 1} if f == 0 else {"v": 0, "missing": True},
                "latency": {"v": 20, "censored": True} if r == 0 else {"v": 7},
            }
            runs.append(record({"n": 9, "f": f}, r, obs))
    write_campaign(tmp_path, {"n": [9], "f": list(range(5))},
                   {"gappy": "proportion", "faultless": "proportion", "latency": "time"}, runs)
    loaded = ds.load(tmp_path)
    assert loaded["gappy"].isna().sum() == 20
    assert loaded["latency_censored"].sum() == 5
    assert (loaded["end_reason"] == "").all()
    assert ds.threshold(loaded, "gappy", over="f", level=0.5).loc[9, "fstar"] == 4
    assert ds.threshold(loaded, "faultless", over="f", level=0.5).empty
    assert list(ds.proportions(loaded, "gappy")["runs"]) == [20, 20, 20, 20]


# ── The report ──────────────────────────────────────────────────────────────


def test_summary_matches_go(lesson15):
    """The statistics of the report are those of the Go summary: Wilson
    intervals, means with their t interval, Kaplan–Meier medians."""
    from pydiasim.report import summary

    with open(DATA / "lesson15" / "summary.csv") as f:
        rows = list(csv.DictReader(f))
    columns = {"proportion": [("", "p"), ("_lo", "lo"), ("_hi", "hi")],
               "time": [("_median", "median")],
               "count": [("_mean", "mean"), ("_lo", "lo"), ("_hi", "hi")]}
    for measure, kind in lesson15.attrs["measures"].items():
        got = summary(lesson15, measure)
        for row in rows:
            key = (row["failure"], int(row["n"]), int(row["retry"]))
            for suffix, column in columns[kind]:
                assert got.loc[key, column] == pytest.approx(float(row[measure + suffix]), abs=1e-4), (measure, key, column)


def test_report(tmp_path):
    pytest.importorskip("matplotlib")
    from pydiasim.report import main

    main([str(DATA / "lesson15"), "--out", str(tmp_path), "--over", "retry", "--series", "failure",
          "--compare", "retry:4:11"])
    text = (tmp_path / "report.md").read_text()
    for measure in ["validity", "latency_100", "on_time", "messages"]:
        assert f"## {measure} (" in text
        assert (tmp_path / f"{measure}_n-12.png").exists()
        assert (tmp_path / f"{measure}_n-12.pdf").exists()
        assert (tmp_path / f"{measure}_n-12.csv").exists()
    assert "## retry: 4 (a) against 11 (b), in pairs" in text
    assert "| crash | 12 | 200 | 15 | 1 |" in text  # on_time: only a in 15 pairs, only b in 1


def test_pairs_are_one_to_one(lesson15):
    """Every run is in at most one pair; groups that do not identify the
    runs (a varying parameter left out of `by`) are an error, not a
    crossing of unrelated runs."""
    got = ds.pairs(lesson15, "on_time", "retry", 4, 11)
    keys = got.drop(columns=["a", "b"])
    assert not keys.duplicated().any()
    with pytest.raises(ValueError, match="by"):
        ds.pairs(lesson15, "on_time", "retry", 4, 11, by=[])


def test_report_without_parameters(tmp_path):
    """A campaign with a single scenario (no parameters) has a report."""
    pytest.importorskip("matplotlib")
    from pydiasim.report import main

    runs = [record({}, r, {"ok": {"v": r % 2}}) for r in range(10)]
    write_campaign(tmp_path, {}, {"ok": "proportion"}, runs)
    main([str(tmp_path), "--out", str(tmp_path / "report")])
    assert "1 scenarios" in (tmp_path / "report" / "report.md").read_text()
