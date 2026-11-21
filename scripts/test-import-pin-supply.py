"""Contract regressions with synthetic artifacts; never imports a production provider."""

import copy
import importlib.util
import json
import unittest
from pathlib import Path

SPEC = importlib.util.spec_from_file_location("supply", Path(__file__).with_name("verify-import-pin-supply.py"))
supply = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(supply)


def raw(value):
    return (json.dumps(value, ensure_ascii=False, indent=2) + "\n").encode("utf-8")


class Bundle:
    def __init__(self):
        for kind in ("release", "manifest", "evidence", "terms", "expected"):
            setattr(self, kind, json.loads((supply.FIXTURE / f"{kind}.json").read_bytes()))

    def pack(self):
        # Rebind for deep semantic tests only. Real supplied release SHA is never recomputed by a loader.
        terms_sha = supply.digest(raw(self.terms))
        self.evidence["termsSnapshot"]["sha256"] = terms_sha
        evidence_sha = supply.digest(raw(self.evidence))
        self.manifest["profiles"][0]["approvalEvidenceSha256"] = evidence_sha
        manifest_sha = supply.digest(raw(self.manifest))
        binding = self.release["profiles"][0]
        binding["approvalEvidenceSha256"] = evidence_sha
        binding["termsSnapshot"]["sha256"] = terms_sha
        self.release["manifestSha256"] = manifest_sha
        artifacts = {supply.digest(raw(value)): raw(value) for value in (self.terms, self.evidence, self.manifest, self.release)}
        return artifacts, supply.digest(raw(self.release))

    def verify(self):
        artifacts, anchor = self.pack()
        return supply.verify_bundle(artifacts, anchor, self.expected["actualBuilds"], set(self.expected["verifiedSupportReports"]))


class SupplyContractTests(unittest.TestCase):
    def reject(self, reason, operation):
        with self.assertRaises(supply.InvalidSupply) as raised:
            operation()
        self.assertEqual(reason, raised.exception.reason)

    def test_fixed_fixture_and_decimal_wire(self):
        artifacts, expected = supply.fixture_inputs()
        result = supply.verify_bundle(artifacts, expected["releaseSha256"], expected["actualBuilds"], set(expected["verifiedSupportReports"]))
        terms = result["synthetic-profile-v1"]["wireTerms"]
        self.assertEqual(expected["wireTerms"], terms)
        self.assertEqual(("0.0100", "0.100", "1.00"), tuple(terms[0][key] for key in ("quantityStep", "priceTick", "contractMultiplier")))
        terms[0]["quantityStep"] = "999"
        self.assertEqual("0.0100", Bundle().verify()["synthetic-profile-v1"]["wireTerms"][0]["quantityStep"])

    def test_strict_json(self):
        cases = [(b'\xef\xbb\xbf{"schemaVersion":1}', "json"),
                 (b'{"schemaVersion":1,"schemaVersion":1}', "duplicate-key"),
                 (b'{"schemaVersion":1} {}', "json"),
                 (b'{"schemaVersion":1,"x":NaN}', "json"),
                 (b'{"schemaVersion":1,"x":Infinity}', "json"),
                 (b'{"schemaVersion":1,"x":"\\ud800"}', "unicode"),
                 (b'{"schemaVersion":1,"x":"\xff"}', "unicode"),
                 (b'{"schemaVersion":1.0}', "schema-version"),
                 (b'{"schemaVersion":1e0}', "schema-version"),
                 (b'{"schemaVersion":true}', "schema-version")]
        for value, reason in cases:
            with self.subTest(raw=value):
                self.reject(reason, lambda: supply.strict_json(value, "manifest"))

    def test_byte_and_depth_boundaries(self):
        for kind, (limit, depth) in supply.LIMITS.items():
            with self.subTest(kind=kind):
                content = b'{}' if kind == "pin" else b'{"schemaVersion":1}'
                self.assertIsInstance(supply.strict_json(content + b" " * (limit - len(content)), kind), dict)
                self.reject("byte-limit", lambda: supply.strict_json(content + b" " * (limit + 1 - len(content)), kind))
                nested = b'{"x":' * (depth + 1) + b'0' + b'}' * (depth + 1)
                self.reject("depth", lambda: supply.strict_json(nested, kind))
        self.assertEqual({"schemaVersion": 1, "literal": "{{[[\\\""},
                         supply.strict_json(b'{"schemaVersion":1,"literal":"{{[[\\\\\\\""}', "evidence"))
        # A scalar count below 32768 can still exceed the UTF-8 byte budget.
        text = '{"x":"' + '\uac00' * 12000 + '"}'
        self.assertLess(len(text), 32768)
        self.reject("byte-limit", lambda: supply.verify_pin(text))

    def test_schema_and_references(self):
        cases = [
            ("unknown manifest field", "shape", lambda b: b.manifest.update(approved=True)),
            ("unknown evidence field", "shape", lambda b: b.evidence.update(manifestSha256="0" * 64)),
            ("unknown release field", "shape", lambda b: b.release.update(defaultProfileID="x")),
            ("unknown descriptor field", "shape", lambda b: b.terms["instruments"][0].update(venue="BINANCE")),
            ("dangling default", "manifest-binding", lambda b: b.manifest.update(defaultProfileID="missing")),
            ("wrong policy binding", "manifest-binding", lambda b: b.manifest["policyBindings"].update(TRADING_DATA_POLICY_V1="missing")),
            ("duplicate profile", "manifest-binding", lambda b: b.manifest["profiles"].append(copy.deepcopy(b.manifest["profiles"][0]))),
            ("unused binding", "manifest-binding", lambda b: b.manifest["policyBindings"].update(UNUSED="synthetic-profile-v1")),
            ("wrong release profile", "release-binding", lambda b: b.release["profiles"][0].update(profileID="other")),
            ("duplicate release profile", "release-binding", lambda b: b.release["profiles"].append(copy.deepcopy(b.release["profiles"][0]))),
            ("wrong evidence profile", "evidence-binding", lambda b: b.evidence.update(profileID="other")),
            ("wrong evidence policy", "evidence-binding", lambda b: b.evidence["policy"].update(retentionPolicy="OTHER_V1")),
            ("same semantic pin different original text", "evidence-binding", lambda b: b.evidence.update(versionSetJSON=json.dumps(json.loads(b.evidence["versionSetJSON"])))),
            ("wrong snapshot ID", "terms-binding", lambda b: b.terms.update(snapshotID="other")),
            ("release terms ref differs", "terms-binding", lambda b: b.release["profiles"][0]["termsSnapshot"].update(snapshotID="other")),
            ("duplicate instrument", "terms-binding", lambda b: b.terms["instruments"].append(copy.deepcopy(b.terms["instruments"][0]))),
            ("empty catalog", "shape", lambda b: b.terms.update(instruments=[])),
            ("terms version mismatch", "terms-map", lambda b: b.terms["instruments"][0].update(instrumentTermsVersion="OTHER_V1")),
            ("missing instrument", "terms-map", lambda b: b.terms["instruments"][0].update(instrumentId="other")),
            ("unsupported scope", "shape", lambda b: b.terms["scope"].update(productFamily="INVERSE_PERPETUAL")),
            ("fractional integer spelling", "shape", lambda b: b.terms["instruments"][0].update(settlementPrecision=8.0)),
            ("numeric decimal", "shape", lambda b: b.terms["instruments"][0].update(priceTick=0.1)),
            ("exponent decimal", "shape", lambda b: b.terms["instruments"][0].update(priceTick="1e-1")),
            ("negative decimal", "shape", lambda b: b.terms["instruments"][0].update(quantityStep="-1")),
            ("zero multiplier", "decimal", lambda b: b.terms["instruments"][0].update(contractMultiplier="0.00")),
            ("current terms version", "text", lambda b: b.terms["instruments"][0].update(instrumentTermsVersion="current")),
            ("measured build mismatch", "build-binding", lambda b: b.expected["actualBuilds"].update(computeArtifactSha256="0" * 64)),
            ("missing measured builds", "build-binding", lambda b: b.expected.update(actualBuilds={})),
            ("missing verified report", "support-report", lambda b: b.expected.update(verifiedSupportReports=[])),
        ]
        for name, reason, mutate in cases:
            with self.subTest(case=name):
                bundle = Bundle()
                mutate(bundle)
                self.reject(reason, bundle.verify)

    def test_identity_hash_and_shape(self):
        original = json.loads(Bundle().manifest["profiles"][0]["versionSetJSON"])
        for field in ("normalizer", "reconstruction", "composite"):
            with self.subTest(hash=field):
                changed = copy.deepcopy(original)
                if field == "composite":
                    changed["versionSetHash"] = "0" * 64
                else:
                    changed[field]["versionSetHash"] = "0" * 64
                self.reject("pin-hash", lambda: supply.verify_pin(json.dumps(changed)))
        for key, value in (("analytics", None), ("unknown", {})):
            with self.subTest(field=key):
                self.reject("pin-shape", lambda: supply.verify_pin(json.dumps(dict(original, **{key: value}))))
        changed = copy.deepcopy(original)
        changed["reconstruction"]["instrumentTermsVersionByInstrument"] = {}
        self.reject("terms-map", lambda: supply.verify_pin(json.dumps(changed)))
        self.reject("duplicate-key", lambda: supply.verify_pin('{"normalizer":{},"normalizer":{}}'))

    def test_digest_length_is_not_a_version_id_limit(self):
        pin = json.loads(Bundle().manifest["profiles"][0]["versionSetJSON"])
        normalizer = pin["normalizer"]
        normalizer["implementationDigest"] = "d" * 201
        normalizer["versionSetHash"] = supply.digest(supply.canonical({k: v for k, v in normalizer.items() if k != "versionSetHash"}).encode())
        pin["versionSetHash"] = supply.digest(supply.canonical({k: pin[k] for k in ("normalizer", "reconstruction")}).encode())

        self.assertEqual(pin, supply.verify_pin(json.dumps(pin)))
        normalizer["adapterVersion"] = "v" * 201
        self.reject("text", lambda: supply.verify_pin(json.dumps(pin)))

    def test_utf16_order_and_no_unicode_normalization(self):
        self.assertEqual('{"\U0001f600":"a","\ue000":"b"}', supply.canonical({'\ue000': 'b', '\U0001f600': 'a'}))
        self.assertNotEqual(supply.canonical({'x': '\u00e9'}), supply.canonical({'x': 'e\u0301'}))

    def test_all_profiles_and_shared_terms_are_validated(self):
        bundle = Bundle()
        evidence_raws = []
        for index in range(16):
            evidence = copy.deepcopy(bundle.evidence)
            evidence["profileID"] = f"profile-{index}"
            evidence["evidenceID"] = f"evidence-{index}"
            evidence["policy"]["dataPolicyVersion"] = f"POLICY_{index}"
            evidence_raws.append(raw(evidence))
        profiles = []
        for value in evidence_raws:
            evidence = json.loads(value)
            profiles.append({"profileID": evidence["profileID"], "policy": evidence["policy"],
                             "versionSetJSON": evidence["versionSetJSON"], "approvalEvidenceSha256": supply.digest(value)})
        bundle.manifest["profiles"] = profiles
        bundle.manifest["policyBindings"] = {p["policy"]["dataPolicyVersion"]: p["profileID"] for p in bundle.manifest["profiles"]}
        bundle.manifest["defaultProfileID"] = "profile-0"
        bundle.release["profiles"] = [
            {"profileID": p["profileID"], "approvalEvidenceSha256": p["approvalEvidenceSha256"],
             "termsSnapshot": copy.deepcopy(bundle.evidence["termsSnapshot"])}
            for p in bundle.manifest["profiles"]
        ]
        bundle.release["manifestSha256"] = supply.digest(raw(bundle.manifest))
        values = evidence_raws + [raw(bundle.terms), raw(bundle.manifest), raw(bundle.release)]
        artifacts = {supply.digest(value): value for value in values}
        anchor = supply.digest(raw(bundle.release))
        def verify(values):
            return supply.verify_bundle(values, anchor, bundle.expected["actualBuilds"], set(bundle.expected["verifiedSupportReports"]))
        self.assertEqual(16, len(verify(artifacts)))
        self.assertEqual(19, len(artifacts))  # Shared snapshot is stored once.
        # Missing a non-default profile is not tolerated by selecting only profile-0.
        del artifacts[supply.digest(evidence_raws[-1])]
        self.reject("inventory", lambda: verify(artifacts))

    def test_catalog_limit_and_snapshot_id_reuse(self):
        bundle = Bundle()
        first = bundle.terms["instruments"][0]
        bundle.terms["instruments"] = [dict(first, instrumentId=f"instrument-{index}") for index in range(128)]
        pin = json.loads(bundle.manifest["profiles"][0]["versionSetJSON"])
        pin["reconstruction"]["instrumentTermsVersionByInstrument"] = {
            item["instrumentId"]: item["instrumentTermsVersion"] for item in bundle.terms["instruments"]
        }
        node = pin["reconstruction"]
        node["versionSetHash"] = supply.digest(supply.canonical({k: v for k, v in node.items() if k != "versionSetHash"}).encode())
        pin["versionSetHash"] = supply.digest(supply.canonical({k: pin[k] for k in ("normalizer", "reconstruction")}).encode())
        bundle.manifest["profiles"][0]["versionSetJSON"] = json.dumps(pin)
        bundle.evidence["versionSetJSON"] = json.dumps(pin)
        self.assertEqual(128, len(bundle.verify()["synthetic-profile-v1"]["wireTerms"]))
        bundle.terms["instruments"].append(dict(first, instrumentId="instrument-129"))
        self.reject("shape", bundle.verify)

        # Two hashes may not claim the same immutable snapshot ID in one release.
        bundle = Bundle()
        artifacts, _ = bundle.pack()
        terms2 = copy.deepcopy(bundle.terms)
        terms2["instruments"][0]["priceTick"] = "0.200"
        evidence2 = copy.deepcopy(bundle.evidence)
        evidence2.update(profileID="second", evidenceID="second")
        evidence2["policy"]["dataPolicyVersion"] = "SECOND_POLICY"
        evidence2["termsSnapshot"]["sha256"] = supply.digest(raw(terms2))
        bundle.manifest["profiles"].append({"profileID": "second", "policy": evidence2["policy"],
                                             "versionSetJSON": evidence2["versionSetJSON"], "approvalEvidenceSha256": supply.digest(raw(evidence2))})
        bundle.manifest["policyBindings"]["SECOND_POLICY"] = "second"
        bundle.release["profiles"].append({"profileID": "second", "approvalEvidenceSha256": supply.digest(raw(evidence2)), "termsSnapshot": evidence2["termsSnapshot"]})
        bundle.release["manifestSha256"] = supply.digest(raw(bundle.manifest))
        values = [raw(bundle.manifest), raw(bundle.release), raw(bundle.evidence), raw(bundle.terms), raw(evidence2), raw(terms2)]
        artifacts = {supply.digest(value): value for value in values}
        self.reject("terms-binding", lambda: supply.verify_bundle(artifacts, supply.digest(raw(bundle.release)), bundle.expected["actualBuilds"], set(bundle.expected["verifiedSupportReports"])))

        # Giving the second snapshot a new ID must not permit conflicting actual terms
        # for an already declared (instrumentId, instrumentTermsVersion).
        terms2["snapshotID"] = "different-snapshot"
        evidence2["termsSnapshot"] = {"snapshotID": terms2["snapshotID"], "sha256": supply.digest(raw(terms2))}
        evidence2_sha = supply.digest(raw(evidence2))
        bundle.manifest["profiles"][1]["approvalEvidenceSha256"] = evidence2_sha
        bundle.release["profiles"][1].update(approvalEvidenceSha256=evidence2_sha, termsSnapshot=evidence2["termsSnapshot"])
        bundle.release["manifestSha256"] = supply.digest(raw(bundle.manifest))
        values = [raw(bundle.manifest), raw(bundle.release), raw(bundle.evidence), raw(bundle.terms), raw(evidence2), raw(terms2)]
        artifacts = {supply.digest(value): value for value in values}
        self.reject("terms-binding", lambda: supply.verify_bundle(artifacts, supply.digest(raw(bundle.release)), bundle.expected["actualBuilds"], set(bundle.expected["verifiedSupportReports"])))

    def test_external_anchor_and_original_bytes(self):
        artifacts, expected = supply.fixture_inputs()
        def verify(values, anchor=expected["releaseSha256"]):
            return supply.verify_bundle(values, anchor, expected["actualBuilds"], set(expected["verifiedSupportReports"]))
        self.reject("trust-anchor", lambda: verify(artifacts, "0" * 64))
        changed = dict(artifacts)
        terms_sha = next(key for key, value in changed.items() if b'"instruments"' in value)
        changed[terms_sha] = changed[terms_sha].replace(b"\n", b"\r\n")
        self.reject("artifact-digest", lambda: verify(changed))
        changed = dict(artifacts)
        changed.pop(terms_sha)
        self.reject("inventory", lambda: verify(changed))
        extra = b'{"unreferenced":true}'
        changed = dict(artifacts, **{supply.digest(extra): extra})
        self.reject("inventory", lambda: verify(changed))
        changed = {supply.digest((str(i) * 262144).encode()): (str(i) * 262144).encode() for i in range(9)}
        changed[expected["releaseSha256"]] = artifacts[expected["releaseSha256"]]
        self.reject("total-byte-limit", lambda: verify(changed))


if __name__ == "__main__":
    unittest.main(verbosity=2)
