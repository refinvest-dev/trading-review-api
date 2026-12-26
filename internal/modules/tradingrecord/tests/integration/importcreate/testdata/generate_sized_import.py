"""Write one synthetic import as V1 and V2 terminal payloads with the Compute serializer.

Run from a Compute checkout (measured at a1c3e52):
    python -B <this file> <review units> <allocations per unit> <output directory> [<spacing seconds> <losses>]

Every review unit is one long position: allocations-1 buys of quantity 1 and one sell that closes it, so a
unit has exactly that many allocations. The bytes written are the ones Compute would deliver. The trades are
synthetic. The Go measurement rebinds job and artifact identifiers to its Run.

The optional arguments make units of two allocations that open <spacing seconds> apart. <losses> is "alternate" for
every other unit or "all". Their sizes and prices differ, as those of real trades do.
"""

import sys
from datetime import UTC, datetime, timedelta
from pathlib import Path

sys.path[:0] = [str(Path.cwd()), str(Path.cwd() / "src")]

from refinvest.application.normalization_payload import build_normalization_payload  # noqa: E402
from refinvest.contracts.normalization.result_integrity import (  # noqa: E402
    RESULT_HASH_SPECIFICATION_V1,
    RESULT_HASH_SPECIFICATION_V2,
    RESULT_SCHEMA_V1,
    RESULT_SCHEMA_V2,
    canonicalize_result,
)
from refinvest.trading_review import normalize_and_reconstruct  # noqa: E402
from tests.trading_review_support import (  # noqa: E402
    input_set_hash_for,
    normalization_identity_for,
    position_row,
    request_for,
    trade_row,
)

units, allocations, out = int(sys.argv[1]), int(sys.argv[2]), Path(sys.argv[3])
if units < 1 or allocations < 2:
    raise SystemExit("need at least one unit of two allocations")

clock = datetime(2026, 1, 1, tzinfo=UTC)


def tick():
    global clock
    clock += timedelta(seconds=1)
    return clock.strftime("%Y-%m-%d %H:%M:%S")


trades, positions, trade_id = [], [], 1000
spacing, losses = (int(sys.argv[4]), sys.argv[5]) if len(sys.argv) > 4 else (0, "")
if spacing and (allocations != 2 or spacing < 2 or losses not in ("alternate", "all")):
    raise SystemExit("spaced units take two allocations, at least 2 seconds and alternate or all")


def spaced(index):
    """One buy and the sell that closes it a second later, one price unit away."""
    global trade_id
    opened = clock + timedelta(seconds=index * spacing)
    at = [(opened + timedelta(seconds=leg)).strftime("%Y-%m-%d %H:%M:%S") for leg in (0, 1)]
    size, price, digit = f"{1 + index * 31 % 9}.{10 + index * 37 % 90}", 60000 + index * 7919 % 5000, index * 7 % 10
    lost = losses == "all" or index % 2 == 0
    entry, leaving = f"{price}.{digit}0", f"{price - 1 if lost else price + 1}.{digit}0"
    pnl = f"-{size}" if lost else size
    trades.append(trade_row(str(trade_id + 1), "BUY", size, entry, "0.00", "0.01USDT", time=at[0]))
    trades.append(trade_row(str(trade_id + 2), "SELL", size, leaving, pnl, "0.01USDT", time=at[1]))
    trade_id += 2
    positions.append(position_row("Long", entry, leaving, size, size, pnl, opened=at[0], closed=at[1]))


for index in range(units if spacing else 0):
    spaced(index)
for _ in range(0 if spacing else units):
    buys = allocations - 1
    opened = None
    for _ in range(buys):
        trade_id += 1
        at = tick()
        opened = opened or at
        trades.append(trade_row(str(trade_id), "BUY", "1", "10.00", "0.00", "0.01USDT", time=at))
    trade_id += 1
    closed = tick()
    pnl = f"{buys}.00"
    trades.append(trade_row(str(trade_id), "SELL", str(buys), "11.00", pnl, "0.01USDT", time=closed))
    positions.append(
        position_row("Long", "10.00", "11.00", str(buys), str(buys), pnl, opened=opened, closed=closed)
    )

request = request_for(trades, positions, artifact_ids=("900", "901"))
identity = normalization_identity_for(request)
result = normalize_and_reconstruct(request)
now = datetime(2026, 2, 1, tzinfo=UTC)

for name, schema, specification in (
    ("v1", RESULT_SCHEMA_V1, RESULT_HASH_SPECIFICATION_V1),
    ("v2", RESULT_SCHEMA_V2, RESULT_HASH_SPECIFICATION_V2),
):
    payload = build_normalization_payload(
        result,
        job_id="job",
        core_logical_job_id="logical",
        core_import_session_id="session",
        core_normalization_run_id="run",
        attempt_token="attempt",
        deletion_generation=0,
        input_set_hash=input_set_hash_for(identity),
        hash_specification_version="TRADING_INPUT_SET_HASH_V1",
        target_version_set=identity["targetVersionSet"],
        artifacts=request.artifacts,
        masking_key=b"synthetic-test-masking-key-32chars",
        created_at=now,
        terminal_at=now,
        instrument_terms=request.instruments,
        result_schema_version=schema,
        result_hash_specification_version=specification,
    )
    (out / f"{name}.json").write_bytes(canonicalize_result(payload))

print(f"trades={len(trades)} inputBytes={sum(len(a.content) for a in request.artifacts)}")
