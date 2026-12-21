"""Run Compute's own analytics input validation on files the Go builder wrote (F1-A04).

    python -I -B scripts/check-analysis-input-compute.py <files-dir> <compute-src-dir>

<files-dir> is what TRADING_REVIEW_ANALYSIS_ARTIFACT_DIR collected from the TestAnalysisInput tests:
one directory per case. <compute-src-dir> is the `src` directory of the Compute commit under test, for
example one extracted with `git archive`. Nothing is written and nothing is sent anywhere.

`--diagnose` additionally rewrites, in memory only, the values Compute a1c3e52 is known to refuse,
so that later checks can be seen. A diagnostic run is never evidence that the files are accepted.

Exit status is 1 when a case is refused.
"""

from __future__ import annotations

import hashlib
import sys
from pathlib import Path


def main() -> int:
    arguments = [a for a in sys.argv[1:] if a != "--diagnose"]
    diagnose = "--diagnose" in sys.argv[1:]
    if len(arguments) != 2:
        print(__doc__)
        return 2
    files, source = Path(arguments[0]), Path(arguments[1]).resolve()
    sys.path.insert(0, str(source))

    from refinvest.application.analytics_input import adapt_inputs
    from refinvest.contracts.analytics import identity as contract
    from refinvest.trading_review.analytics import calculate_behavior_metrics

    if source not in Path(contract.__file__).resolve().parents:
        print("Compute was imported from somewhere else:", contract.__file__)
        return 2

    def run(case: Path) -> str:
        def read(name: str) -> bytes:
            return (case / name).read_bytes()

        ledger_bytes, manifest_bytes = read("ledger.json"), read("manifest.json")
        identity = contract.strict_json(read("identity.json"))
        for name, body in (
            ("ledgerRevisionContent", ledger_bytes),
            ("reconciliationManifest", manifest_bytes),
        ):
            if (
                identity[name]["byteSize"] != len(body)
                or identity[name]["sha256"] != hashlib.sha256(body).hexdigest()
            ):
                return f"{name} does not describe its file"

        request = {
            "ledgerRevisionId": identity["ledgerRevisionId"],
            "inputIdentity": identity,
            "expectedInputHash": read("input-hash.txt").decode(),
            "inputHashSpecificationVersion": identity["hashSpecificationVersion"],
            "analysisConfig": contract.strict_json(read("config.json")),
            "analysisConfigHash": identity["analysisConfigHash"],
            "targetVersionSet": identity["targetVersionSet"],
            "capabilitySnapshot": identity["capabilitySnapshot"],
            "resultSchemaVersion": contract.RESULT_SCHEMA,
            "resultHashSpecificationVersion": contract.RESULT_HASH_SPEC,
            "ledgerRevisionContent": identity["ledgerRevisionContent"],
            "reconciliationManifest": identity["reconciliationManifest"],
        }
        ledger = contract.strict_json(ledger_bytes)
        manifest = contract.strict_json(manifest_bytes)

        stage = "identity"
        try:
            contract.validate_create_identity(request)
            stage = "version set"
            version_set = request["targetVersionSet"]
            contract.require_supported_version_set(
                version_set, version_set["implementationDigest"]
            )
            if diagnose:
                ledger["canonicalSchemaVersion"] = "CANONICAL_V1"
                ledger["reviewUnitSchemaVersion"] = "REVIEW_UNIT_V1"
                manifest["manifestVersion"] = "MANIFEST_V1"
                manifest["counts"]["sourceEvidenceSnapshotCount"] = len(
                    ledger["sourceEvidenceReferences"]
                )
                manifest["manifestHash"] = contract.jcs_sha256(
                    {k: v for k, v in manifest.items() if k != "manifestHash"}
                )
                identity["reconciliationManifest"]["manifestHash"] = manifest["manifestHash"]
            stage = "input"
            episodes, records, instruments, config = adapt_inputs(request, ledger, manifest)
            stage = "metrics"
            metrics = calculate_behavior_metrics(
                episodes=episodes,
                canonical_records=records,
                instruments=instruments,
                analysis_config=config,
            )
        except (KeyError, TypeError, ValueError) as error:
            return f"refused at {stage}: {type(error).__name__} {getattr(error, 'code', error)}"
        return (
            f"accepted: {len(records)} records, {len(episodes)} review units, "
            f"{len(metrics)} metrics"
        )

    cases = sorted(path for path in files.iterdir() if path.is_dir())
    refused = not cases
    for case in cases:
        outcome = run(case)
        refused = refused or not outcome.startswith("accepted")
        print(f"{'DIAGNOSTIC ' if diagnose else ''}{case.name}: {outcome}")
    return 1 if refused else 0


if __name__ == "__main__":
    sys.exit(main())
