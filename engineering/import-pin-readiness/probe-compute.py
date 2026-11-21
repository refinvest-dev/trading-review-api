"""Read-only source/fixture observation. No approved catalog or build is produced."""
import copy
import hashlib
import importlib.util
import json
import sys
from pathlib import Path

import argparse

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('--compute-root', required=True, type=Path)
args = parser.parse_args()
COMPUTE = args.compute_root.resolve(strict=True)
GO = Path(__file__).resolve().parents[2]
assert (COMPUTE / 'src/refinvest/trading_review/versions.py').is_file()
sys.dont_write_bytecode = True
sys.path[:0] = [str(COMPUTE), str(COMPUTE / 'src')]

from pydantic import ValidationError
from refinvest.application.normalization_execution import _instrument
from refinvest.api.schemas.trading_review_jobs import PinnedInstrumentTermsTransport
from refinvest.contracts.normalization.identity import DeclaredProduct, TargetVersionSet, supports_target_version_set
from refinvest.trading_review import normalize_and_reconstruct
from refinvest.trading_review.versions import SUPPORTED_VERSION_SET
from tests.trading_review_support import simple_long_request, normalization_identity_for

spec = importlib.util.spec_from_file_location('supply', GO / 'scripts/verify-import-pin-supply.py')
supply = importlib.util.module_from_spec(spec)
spec.loader.exec_module(supply)

request = simple_long_request()
pin = normalization_identity_for(request)['targetVersionSet']
for name in ['normalizer', 'reconstruction']:
    node = pin[name]
    node['versionSetHash'] = hashlib.sha256(supply.canonical({k: v for k, v in node.items() if k != 'versionSetHash'}).encode('utf-8')).hexdigest()
pin['versionSetHash'] = hashlib.sha256(supply.canonical({k: pin[k] for k in ['normalizer', 'reconstruction']}).encode('utf-8')).hexdigest()
assert supply.verify_pin(json.dumps(pin)) == pin
versions = {t.instrument_id: t.instrument_terms_version for t in request.instruments}
assert supports_target_version_set(TargetVersionSet.model_validate(pin), versions)
observations = {'matching_source_bridge': True, 'bad_hash_still_accepted_by_current_bridge': {},
                'unapproved_fixture_terms_only': True, 'production_approval': False}
for name in ['normalizer', 'reconstruction', 'composite']:
    altered = copy.deepcopy(pin)
    if name == 'composite':
        altered['versionSetHash'] = '0' * 64
    else:
        altered[name]['versionSetHash'] = '0' * 64
    assert supports_target_version_set(TargetVersionSet.model_validate(altered), versions)
    try:
        supply.verify_pin(json.dumps(altered))
    except supply.InvalidSupply as error:
        assert error.reason == 'pin-hash'
    else:
        raise AssertionError('Reference hash checker unexpectedly accepted a changed hash')
    observations['bad_hash_still_accepted_by_current_bridge'][name] = True
altered = copy.deepcopy(pin)
altered['normalizer']['adapterVersion'] += '_UNSUPPORTED'
assert not supports_target_version_set(TargetVersionSet.model_validate(altered), versions)
assert not supports_target_version_set(TargetVersionSet.model_validate(pin), dict(versions, UNAPPROVED='TERMS_V1'))
observations['wrong_version_and_terms_map_rejected'] = True

term = request.instruments[0]
wire = {'instrumentId': term.instrument_id, 'venueSymbol': term.venue_symbol,
        'settlementAsset': term.settlement_asset, 'quantityStep': term.quantity_step.source_lexeme,
        'priceTick': term.price_tick.source_lexeme, 'contractMultiplier': term.contract_multiplier.source_lexeme,
        'settlementPrecision': term.settlement_precision, 'instrumentTermsVersion': term.instrument_terms_version}
fixture_wire = dict(wire)
wire.update(quantityStep='0.0100', priceTick='0.0100', contractMultiplier='1.00')
dto = PinnedInstrumentTermsTransport.model_validate(wire)
assert dto.model_dump(by_alias=True) == wire
restored = _instrument(dto.model_dump(by_alias=True))
assert (restored.quantity_step.source_lexeme, restored.price_tick.source_lexeme, restored.contract_multiplier.source_lexeme) == ('0.0100', '0.0100', '1.00')
observations['actual_dto_descriptor_lexeme_roundtrip'] = True
altered_terms = dict(wire, priceTick='0.0200')
changed = _instrument(altered_terms)
assert supports_target_version_set(TargetVersionSet.model_validate(pin), {changed.instrument_id: changed.instrument_terms_version})
observations['same_version_changed_actual_value_not_checked_by_bridge'] = True
try:
    DeclaredProduct.model_validate({'venue': 'BINANCE', 'productFamily': 'LINEAR_PERPETUAL', 'settlementAsset': 'USDC'})
except ValidationError:
    observations['declared_product_usdc_rejected'] = True
else:
    raise AssertionError('Current declared product unexpectedly permits USDC')

outcome = normalize_and_reconstruct(request)
assert len(outcome.episodes) == 1 and outcome.quality_report.eligible_count == 1
observations['synthetic_engine_episode_and_eligible_count'] = [1, 1]
print(json.dumps({'classification': 'UNAPPROVED_SOURCE_FIXTURE_OBSERVATION',
                  'hashSpecificationVersion': supply.SPECIFICATION, 'pin': pin,
                  'fixtureTerms': fixture_wire, 'decimalRoundtripFixture': wire,
                  'observations': observations}, ensure_ascii=False, indent=2))
