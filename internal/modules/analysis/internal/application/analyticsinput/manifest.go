package analyticsinput

import (
	"encoding/json"
	"slices"
	"strconv"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/analyticsinput"
	revision "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analyticsrevision"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

// manifest is the verified published ReconciliationManifestPayload.
type manifest struct {
	canonical []byte
	// units are the review unit IDs the supplement has to cover one to one.
	units map[string]bool
}

// readManifest recomputes manifestHash over the whole payload but that property, and requires the
// values it shares with the header to agree.
func readManifest(header revision.Revision) (manifest, error) {
	decoded, err := canonicaljson.Decode(string(header.ManifestJSON))
	if err != nil {
		return manifest{}, contract.ErrIntegrity
	}
	payload, ok := decoded.(map[string]any)
	if !ok {
		return manifest{}, contract.ErrIntegrity
	}

	hashed := make(map[string]any, len(payload))
	for name, value := range payload {
		if name != "manifestHash" {
			hashed[name] = value
		}
	}
	sum, err := canonicaljson.Hash(hashed)
	if err != nil || sum != header.ManifestHash || payload["manifestHash"] != header.ManifestHash ||
		payload["canonicalRecordSetHash"] != header.LedgerContentHash {
		return manifest{}, contract.ErrIntegrity
	}

	counts, _ := payload["counts"].(map[string]any)
	units, _ := payload["reviewUnits"].([]any)
	if counts["canonicalRecordCount"] != count(header.CanonicalRecordCount) ||
		counts["reviewUnitCount"] != count(header.ReviewUnitCount) || int64(len(units)) != header.ReviewUnitCount {
		return manifest{}, contract.ErrIntegrity
	}

	capability, _ := payload["capability"].([]any)
	if !slices.EqualFunc(capability, header.Capabilities, func(declared any, stored string) bool {
		return declared == stored
	}) {
		return manifest{}, contract.ErrIntegrity
	}

	out := manifest{units: make(map[string]bool, len(units))}
	for _, raw := range units {
		unit, _ := raw.(map[string]any)
		id, _ := unit["reviewUnitId"].(string)
		if id == "" || out.units[id] {
			return manifest{}, contract.ErrIntegrity
		}
		out.units[id] = true
	}

	if out.canonical, err = canonicaljson.Marshal(payload); err != nil {
		return manifest{}, contract.ErrIntegrity
	}

	return out, nil
}

func count(n int64) json.Number { return json.Number(strconv.FormatInt(n, 10)) }
