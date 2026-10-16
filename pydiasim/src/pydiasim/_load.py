"""Reading the results of a DIASIM campaign."""

import json
from pathlib import Path

import pandas as pd

# The fields of a run record that are not parameters or measures.
RUN_FIELDS = ["replica", "replication", "seed", "steps", "end", "end_reason"]


def load(directory):
    """Read the runs of a campaign into a DataFrame, one row per run.

    directory is where the campaign wrote its results (Options.Out in Go):
    it must hold runs.jsonl and campaign.json.

    The columns are, in order: the parameters of the campaign; the fields
    of the run (replica, replication, seed, steps, end, end_reason); one
    column per measure, named after it. A proportion is 1.0 or 0.0, a value
    or a count is its number, a time is the time of the event, or the end
    of the run when the event did not happen; for a time measure, the
    column <name>_censored says whether the event did not happen. A measure
    that does not apply to a run (Missing in Go) is NaN.

    The declaration of the campaign is in the attributes of the DataFrame:
    attrs["parameters"] (the names, in order), attrs["measures"] (name ->
    kind: "proportion", "value", "count" or "time"), attrs["confidence"]
    (of the intervals, 0.95 unless the campaign says otherwise) and
    attrs["campaign"] (all of campaign.json).
    """
    directory = Path(directory)
    with open(directory / "campaign.json") as f:
        campaign = json.load(f)
    parameters = [p["name"] for p in campaign["parameters"]]
    measures = {m["name"]: m["kind"] for m in campaign["measures"]}
    clash = set(parameters) & (set(RUN_FIELDS) | set(measures))
    if clash:
        raise ValueError(f"{directory}: parameters named like a field or a measure: {sorted(clash)}")

    rows = []
    with open(directory / "runs.jsonl") as f:
        for line_number, line in enumerate(f, 1):
            record = json.loads(line)
            row = {p: record["scenario"][p] for p in parameters}
            for field in RUN_FIELDS:
                row[field] = record.get(field, "" if field == "end_reason" else 0)
            observations = record["measures"]
            for name, kind in measures.items():
                if name not in observations:
                    raise ValueError(f"{directory}/runs.jsonl:{line_number}: no measure {name!r}")
                obs = observations[name]
                row[name] = float("nan") if obs.get("missing") else obs.get("v", 0)
                if kind == "time":
                    row[name + "_censored"] = bool(obs.get("censored")) and not obs.get("missing")
            rows.append(row)

    runs = pd.DataFrame(rows)
    confidence = campaign.get("replications", {}).get("confidence") or 0.95
    runs.attrs = {
        "parameters": parameters,
        "measures": measures,
        "confidence": confidence,
        "campaign": campaign,
    }
    return runs
