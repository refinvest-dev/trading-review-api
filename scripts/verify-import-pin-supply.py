"""Static supply-contract checker. This is not a runtime provider or release approver."""

from __future__ import annotations

import hashlib
import json
import re
import unicodedata
from decimal import Decimal
from pathlib import Path

from jsonschema import Draft202012Validator, ValidationError
from referencing import Registry, Resource

ROOT = Path(__file__).resolve().parents[1]
DESIGN = ROOT / "docs/design"
FIXTURE = ROOT / "scripts/testdata/import-pin-supply"
SPECIFICATION = "TRADING_IMPORT_NORMALIZATION_PIN_HASH_V1"
LIMITS = {"release": (32768, 4), "manifest": (262144, 4),
          "evidence": (65536, 2), "terms": (262144, 3), "pin": (32768, 3)}
TOTAL_BYTES = 2 * 1024 * 1024
MAX_ARTIFACTS = 34  # release + manifest + at most 16 evidence and 16 terms
SHA = re.compile(r"[0-9a-f]{64}\Z")


class InvalidSupply(ValueError):
    """Safe static diagnostic; these reasons are not public API error codes."""

    def __init__(self, reason: str):
        super().__init__(reason)
        self.reason = reason


def require(condition: bool, reason: str) -> None:
    if not condition:
        raise InvalidSupply(reason)


def digest(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def unique_object(pairs: list[tuple[str, object]]) -> dict:
    result = {}
    for key, value in pairs:
        require(key not in result, "duplicate-key")
        result[key] = value
    return result


def reject_constant(_: str) -> None:
    raise InvalidSupply("json")


def check_unicode(value: object) -> None:
    if isinstance(value, str):
        require(not any(0xD800 <= ord(c) <= 0xDFFF for c in value), "unicode")
    elif isinstance(value, dict):
        for key, child in value.items():
            check_unicode(key)
            check_unicode(child)
    elif isinstance(value, list):
        for child in value:
            check_unicode(child)


def strict_json(raw: bytes, kind: str) -> dict:
    byte_limit, depth_limit = LIMITS[kind]
    require(len(raw) <= byte_limit, "byte-limit")
    try:
        text = raw.decode("utf-8")
    except UnicodeError:
        raise InvalidSupply("unicode") from None
    require(not text.startswith("\ufeff"), "json")

    # Bound nesting BEFORE json.loads builds containers; braces inside strings do not count.
    depth = 0
    quoted = escaped = False
    for c in text:
        if quoted:
            if escaped:
                escaped = False
            elif c == "\\":
                escaped = True
            elif c == '"':
                quoted = False
        elif c == '"':
            quoted = True
        elif c in "{[":
            depth += 1
            require(depth <= depth_limit, "depth")
        elif c in "}]":
            depth -= 1

    try:
        value = json.loads(text, object_pairs_hook=unique_object, parse_constant=reject_constant)
    except (json.JSONDecodeError, ValueError) as error:
        if isinstance(error, InvalidSupply):
            raise
        raise InvalidSupply("json") from None
    check_unicode(value)
    require(isinstance(value, dict), "shape")
    if kind != "pin":
        require(type(value.get("schemaVersion")) is int and value["schemaVersion"] == 1, "schema-version")
    return value


def validators() -> dict[str, Draft202012Validator]:
    schemas = {kind: json.loads((DESIGN / f"import-pin-{kind}-v1.schema.json").read_text(encoding="utf-8"))
               for kind in ("manifest", "evidence", "terms", "release")}
    registry = Registry().with_resources(
        (name, Resource.from_contents(schema))
        for kind, schema in schemas.items()
        for name in (f"import-pin-{kind}-v1.schema.json",)
    )
    # No network retriever is installed; refs resolve only these repository schemas.
    for schema in schemas.values():
        Draft202012Validator.check_schema(schema)
    return {kind: Draft202012Validator(schema, registry=registry) for kind, schema in schemas.items()}


def validate_shape(value: dict, validator: Draft202012Validator) -> None:
    try:
        validator.validate(value)
    except ValidationError:
        raise InvalidSupply("shape") from None


def immutable_text(value: object, maximum: int | None = 200, *, version: bool = True) -> None:
    require(isinstance(value, str) and len(value) >= 1, "text")
    require(maximum is None or len(value) <= maximum, "text")
    require(value.strip() == value and not any(unicodedata.category(c) == "Cc" for c in value), "text")
    if version:
        require(value.lower() not in {"latest", "current"}, "text")


def canonical(value: object) -> str:
    # Scoped ADR-085 JCS: only strings/objects. It is not a general numeric JSON codec.
    if isinstance(value, str):
        return json.dumps(value, ensure_ascii=False, separators=(",", ":"))
    require(isinstance(value, dict), "pin-shape")
    keys = sorted(value, key=lambda key: key.encode("utf-16-be"))
    return "{" + ",".join(canonical(key) + ":" + canonical(value[key]) for key in keys) + "}"


def verify_pin(text: str) -> dict:
    pin = strict_json(text.encode("utf-8"), "pin")
    normalizer = {"sourceDialectVersionsByArtifactRole", "adapterVersion", "normalizerVersion",
                  "canonicalSchemaVersion", "implementationDigest", "versionSetHash"}
    reconstruction = {"instrumentTermsVersionByInstrument", "reconstructionPolicyVersion", "reconciliationVersion",
                      "reviewUnitSchemaVersion", "evidenceSchemaVersion", "implementationDigest", "versionSetHash"}
    require(set(pin) == {"normalizer", "reconstruction", "versionSetHash"}, "pin-shape")
    for name, fields in (("normalizer", normalizer), ("reconstruction", reconstruction)):
        node = pin[name]
        require(isinstance(node, dict) and set(node) == fields, "pin-shape")
        for key, value in node.items():
            if key in {"sourceDialectVersionsByArtifactRole", "instrumentTermsVersionByInstrument"}:
                require(isinstance(value, dict), "pin-shape")
                if name == "normalizer":
                    require(set(value) == {"TRADE_HISTORY", "POSITION_HISTORY"}, "pin-shape")
                else:
                    require(1 <= len(value) <= 128, "terms-map")
                for map_key, map_value in value.items():
                    immutable_text(map_key, version=False)
                    immutable_text(map_value)
            elif key == "versionSetHash":
                require(isinstance(value, str) and SHA.fullmatch(value) is not None, "pin-shape")
            else:
                immutable_text(value, maximum=None if key == "implementationDigest" else 200,
                               version=key != "implementationDigest")
        projection = {key: value for key, value in node.items() if key != "versionSetHash"}
        require(digest(canonical(projection).encode("utf-8")) == node["versionSetHash"], "pin-hash")
    require(isinstance(pin["versionSetHash"], str) and SHA.fullmatch(pin["versionSetHash"]) is not None, "pin-shape")
    require(digest(canonical({key: pin[key] for key in ("normalizer", "reconstruction")}).encode("utf-8")) == pin["versionSetHash"], "pin-hash")
    return pin


def verify_manifest(manifest: dict) -> dict:
    profiles = {}
    for profile in manifest["profiles"]:
        profile_id = profile["profileID"]
        require(profile_id not in profiles, "manifest-binding")
        for value in profile["policy"].values():
            immutable_text(value, 100)
        profiles[profile_id] = verify_pin(profile["versionSetJSON"])
        require(manifest["policyBindings"].get(profile["policy"]["dataPolicyVersion"]) == profile_id, "manifest-binding")
    require(len(manifest["policyBindings"]) == len(profiles), "manifest-binding")
    require(set(manifest["policyBindings"].values()) == set(profiles), "manifest-binding")
    require(manifest["defaultProfileID"] in profiles, "manifest-binding")
    return profiles


def verify_terms(snapshot: dict, pin: dict) -> list[dict]:
    terms = {}
    for item in snapshot["instruments"]:
        instrument_id = item["instrumentId"]
        require(instrument_id not in terms, "terms-binding")
        for key in ("instrumentId", "venueSymbol", "settlementAsset", "instrumentTermsVersion"):
            immutable_text(item[key], 100 if key == "settlementAsset" else 200, version=key == "instrumentTermsVersion")
        for key in ("quantityStep", "priceTick", "contractMultiplier"):
            require(Decimal(item[key]) > 0, "decimal")
        require(type(item["settlementPrecision"]) is int, "shape")
        terms[instrument_id] = item["instrumentTermsVersion"]
    require(terms == pin["reconstruction"]["instrumentTermsVersionByInstrument"], "terms-map")
    # Exact existing eight-field Compute transport, copied without float conversion or reordering.
    return [dict(item) for item in snapshot["instruments"]]


def verify_bundle(artifacts: dict[str, bytes], trusted_release_sha256: str,
                  actual_builds: dict[str, str], verified_support_reports: set[str]) -> dict:
    """Verify bindings using EXTERNAL inputs; synthetic inputs never constitute approval."""
    require(bool(SHA.fullmatch(trusted_release_sha256)) and trusted_release_sha256 in artifacts, "trust-anchor")
    require(len(artifacts) <= MAX_ARTIFACTS, "inventory")
    require(sum(len(raw) for raw in artifacts.values()) <= TOTAL_BYTES, "total-byte-limit")
    require(all(len(raw) <= LIMITS["manifest"][0] for raw in artifacts.values()), "byte-limit")
    for key, raw in artifacts.items():
        require(digest(raw) == key, "artifact-digest")
    shapes = validators()
    used = set()

    def load(sha256: str, kind: str) -> dict:
        require(sha256 in artifacts, "inventory")
        used.add(sha256)
        value = strict_json(artifacts[sha256], kind)
        validate_shape(value, shapes[kind])
        return value

    release = load(trusted_release_sha256, "release")
    manifest = load(release["manifestSha256"], "manifest")
    pins = verify_manifest(manifest)
    release_profiles = {item["profileID"]: item for item in release["profiles"]}
    require(len(release_profiles) == len(release["profiles"]) and set(release_profiles) == set(pins), "release-binding")
    result = {}
    snapshot_ids = {}
    evidence_ids = {}
    descriptor_bindings = {}
    for profile in manifest["profiles"]:
        profile_id = profile["profileID"]
        binding = release_profiles[profile_id]
        evidence_sha = profile["approvalEvidenceSha256"]
        require(binding["approvalEvidenceSha256"] == evidence_sha, "release-binding")
        evidence = load(evidence_sha, "evidence")
        require(evidence["profileID"] == profile_id and evidence["policy"] == profile["policy"]
                and evidence["versionSetJSON"] == profile["versionSetJSON"], "evidence-binding")
        require(evidence_ids.setdefault(evidence["evidenceID"], evidence_sha) == evidence_sha, "evidence-binding")
        require(evidence["termsSnapshot"] == binding["termsSnapshot"], "terms-binding")
        require(evidence["buildBindings"] == actual_builds, "build-binding")
        require(evidence["supportReportSha256"] in verified_support_reports, "support-report")
        ref = evidence["termsSnapshot"]
        require(snapshot_ids.setdefault(ref["snapshotID"], ref["sha256"]) == ref["sha256"], "terms-binding")
        snapshot = load(ref["sha256"], "terms")
        require(snapshot["snapshotID"] == ref["snapshotID"], "terms-binding")
        wire_terms = verify_terms(snapshot, pins[profile_id])
        for descriptor in wire_terms:
            identity = (descriptor["instrumentId"], descriptor["instrumentTermsVersion"])
            require(descriptor_bindings.setdefault(identity, descriptor) == descriptor, "terms-binding")
        result[profile_id] = {"versionSetJSON": profile["versionSetJSON"], "wireTerms": wire_terms}
    require(used == set(artifacts), "inventory")
    return result


def read_bounded(path: Path, limit: int) -> bytes:
    with path.open("rb") as stream:
        raw = stream.read(limit + 1)
    require(len(raw) <= limit, "byte-limit")
    return raw


def fixture_inputs() -> tuple[dict, dict]:
    artifacts = {}
    for kind in ("release", "manifest", "evidence", "terms"):
        raw = read_bounded(FIXTURE / f"{kind}.json", LIMITS[kind][0])
        artifacts[digest(raw)] = raw
    expected = json.loads(read_bounded(FIXTURE / "expected.json", 32768).decode("utf-8"))
    return artifacts, expected


def main() -> None:
    artifacts, expected = fixture_inputs()
    result = verify_bundle(artifacts, expected["releaseSha256"], expected["actualBuilds"], set(expected["verifiedSupportReports"]))
    profile = result["synthetic-profile-v1"]
    require(profile["wireTerms"] == expected["wireTerms"], "terms-binding")
    require(json.loads(profile["versionSetJSON"])["versionSetHash"] == expected["versionSetHash"], "pin-hash")
    print(json.dumps({"staticContractOnly": True, "profiles": len(result), "artifacts": len(artifacts),
                      "originalBytes": sum(map(len, artifacts.values())), "runtimeApproval": False}))


if __name__ == "__main__":
    main()
