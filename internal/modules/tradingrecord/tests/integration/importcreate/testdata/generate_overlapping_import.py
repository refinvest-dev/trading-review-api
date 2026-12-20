"""Write overlapping-import-v1.json and overlapping-import-v2.json with the Compute serializer.

Run from a Compute checkout (the fixture was written at a1c3e52):
    python -B <this file> <V1 output path> <V2 output path>

The V2 documents name the instrument of the Go fixture's pinned terms: Go compares the settlement asset of a V2
result with those terms, which it does not do for V1.

Sessions hold synthetic trades only. Artifact IDs are the ones the Go test registers, because Compute derives
sourceEvidenceSnapshotId from them.
"""

import json
import sys
from dataclasses import replace
from datetime import UTC, datetime
from pathlib import Path

sys.path[:0] = [str(Path.cwd()), str(Path.cwd() / "src")]

from refinvest.application.normalization_payload import build_normalization_payload  # noqa: E402
from refinvest.contracts.normalization.result_integrity import (  # noqa: E402
    RESULT_HASH_SPECIFICATION_V1,
    RESULT_HASH_SPECIFICATION_V2,
    RESULT_SCHEMA_V1,
    RESULT_SCHEMA_V2,
)
from refinvest.trading_review import normalize_and_reconstruct  # noqa: E402
from tests.trading_review_support import (  # noqa: E402
    input_set_hash_for,
    normalization_identity_for,
    position_row,
    request_for,
    trade_row,
)

FIRST_TRADES = [
    trade_row("101", "BUY", "2", "10.00"),
    trade_row("102", "SELL", "2", "11.00", "2.00", time="2026-01-02 10:05:01"),
]
FIRST_POSITION = [position_row("Long", "10.00", "11.00", "2", "2", "2.00")]
NEW_TRADES = [
    trade_row("103", "BUY", "1", "12.00", time="2026-01-03 10:00:01"),
    trade_row("104", "SELL", "1", "13.00", "1.00", time="2026-01-03 10:05:01"),
]
NEW_POSITION = [
    position_row("Long", "12.00", "13.00", "1", "1", "1.00",
                 opened="2026-01-03 10:00:01", closed="2026-01-03 10:05:01")
]
PINNED_INSTRUMENT = "instrument-example"  # scripts/testdata/import-pin-supply/terms.json
# Same trades as the first Session with another fee: FEE records change, EXECUTION and PNL records do not.
CHANGED_FEES = [row[:7] + ["0.01USDT"] + row[8:] for row in FIRST_TRADES]


def payload(trades, positions, artifact_ids, schema, hash_specification):
    request = request_for(trades, positions, artifact_ids=artifact_ids)
    if schema == RESULT_SCHEMA_V2:
        instruments = tuple(replace(item, instrument_id=PINNED_INSTRUMENT) for item in request.instruments)
        request = replace(request, instruments=instruments)
    identity = normalization_identity_for(request)
    now = datetime(2026, 1, 4, tzinfo=UTC)
    return build_normalization_payload(
        normalize_and_reconstruct(request), job_id="job", core_logical_job_id="logical",
        core_import_session_id="session", core_normalization_run_id="run", attempt_token="attempt",
        deletion_generation=0, input_set_hash=input_set_hash_for(identity),
        hash_specification_version="TRADING_INPUT_SET_HASH_V1", target_version_set=identity["targetVersionSet"],
        artifacts=request.artifacts, masking_key=b"synthetic-test-masking-key-32chars",
        created_at=now, terminal_at=now, instrument_terms=request.instruments,
        result_schema_version=schema, result_hash_specification_version=hash_specification,
    )


def documents(schema, hash_specification):
    def build(trades, positions, artifact_ids):
        return payload(trades, positions, artifact_ids, schema, hash_specification)

    return {
        "first": build(FIRST_TRADES, FIRST_POSITION, ("800", "801")),
        "overlapping": build(FIRST_TRADES + NEW_TRADES, FIRST_POSITION + NEW_POSITION, ("900", "901")),
        "changedFees": build(CHANGED_FEES, FIRST_POSITION, ("900", "901")),
        "separate": build(NEW_TRADES, NEW_POSITION, ("900", "901")),
    }


for path, pair in zip(
    sys.argv[1:3],
    ((RESULT_SCHEMA_V1, RESULT_HASH_SPECIFICATION_V1), (RESULT_SCHEMA_V2, RESULT_HASH_SPECIFICATION_V2)),
    strict=True,
):
    Path(path).write_text(json.dumps(documents(*pair), indent=1) + "\n", encoding="utf-8", newline="\n")
