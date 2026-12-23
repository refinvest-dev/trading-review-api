package importpins

import (
	"errors"
	"maps"
	"unicode/utf8"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/versionset"
)

// PinnedValues owns a structural metadata copy. It is neither registry approval
// nor a promise that raw JSON matches typed values; the decoding adapter binds them.
type PinnedValues struct {
	policy   importing.Policy
	versions versionset.Versions
	raw      string
}

const MaxPinBytes = 32768

var (
	ErrInvalidValues      = errors.New("invalid import pin values")
	ErrUnsupportedProfile = errors.New("unsupported import pin profile")
	ErrBinding            = errors.New("import pin binding mismatch")
	ErrIdentity           = errors.New("import pin identity mismatch")
	ErrBudget             = errors.New("import pin input budget exceeded")
)

// NewPinnedValues copies metadata already interpreted by a profile-specific
// decoder. Common copying must not impose the new Native hash rule on legacy data.
func NewPinnedValues(selection Selection) (PinnedValues, error) {
	if len(selection.VersionsJSON) > MaxPinBytes {
		return PinnedValues{}, ErrBudget
	}
	if !importing.ValidPins(selection.Policy, selection.Versions) ||
		selection.VersionsJSON == "" || !utf8.ValidString(selection.VersionsJSON) {
		return PinnedValues{}, ErrInvalidValues
	}
	return PinnedValues{
		policy:   selection.Policy,
		versions: copyVersions(selection.Versions),
		raw:      selection.VersionsJSON,
	}, nil
}

func (p PinnedValues) Policy() importing.Policy { return p.policy }

func (p PinnedValues) Versions() versionset.Versions { return copyVersions(p.versions) }

func (p PinnedValues) VersionsJSON() string { return p.raw }

func (p PinnedValues) valid() bool {
	return p.raw != "" && len(p.raw) <= MaxPinBytes && utf8.ValidString(p.raw) &&
		importing.ValidPins(p.policy, p.versions)
}

func copyVersions(v versionset.Versions) versionset.Versions {
	v.Reconstruction.InstrumentTermsVersionByInstrument = maps.Clone(v.Reconstruction.InstrumentTermsVersionByInstrument)
	if v.Analytics != nil {
		analytics := *v.Analytics
		analytics.MetricDefinitionVersionsByMetricID = maps.Clone(analytics.MetricDefinitionVersionsByMetricID)
		v.Analytics = &analytics
	}
	return v
}
