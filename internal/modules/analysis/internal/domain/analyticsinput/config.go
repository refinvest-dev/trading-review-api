// Package analyticsinput owns the ADR-069 identity of an analysis input: the AnalysisConfig, the target
// VersionSet and the hash over them and the two input files. It has no SQL, HTTP or clock.
package analyticsinput

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
	"github.com/refinvest-dev/trading-review-api/internal/platform/ianazone"
)

var (
	ErrInvalidConfig     = errors.New("invalid analysis config")
	ErrInvalidVersionSet = errors.New("invalid analytics version set")
	ErrInvalidIdentity   = errors.New("invalid analytics input identity")
)

// The values InternalAnalysisConfig fixes for schema version 1.
const (
	configSchemaVersion      = "1"
	outcomeBasis             = "NET_TRADING_PNL"
	fundingTreatment         = "EXCLUDED"
	eligibleReviewUnitPolicy = "COMPLETE_AND_RECONCILED_ONLY"
	reversalTreatment        = "SEPARATE"
	reentryWindow            = "PT30M"
	baselinePolicy           = "PRIOR_PERIOD_SAME_INSTRUMENT_DIRECTION"
)

// instant is the only accepted spelling of a period end: UTC, at most microseconds, no trailing zero.
var instant = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{0,5}[1-9])?Z$`)

// Period is half open: a start is included and an end is not.
type Period struct{ StartInclusive, EndExclusive string }

type MetricMinimums struct {
	ReentryEligibleLosses int64
	ExposurePairs         int64
	PriorBaselineEpisodes int64
	HoldingWins           int64
	HoldingLosses         int64
}

type FindingMinimums struct {
	ReentryEligibleLosses int64
	ExposurePairs         int64
	HoldingWins           int64
	HoldingLosses         int64
}

// ConfigParams holds the values a config may choose. Its other properties are fixed by the schema.
type ConfigParams struct {
	Period                  Period
	ReviewTimezone          string
	TimezoneDatabaseVersion string
	MetricMinimums          MetricMinimums
	FindingMinimums         FindingMinimums
}

// Config is a valid InternalAnalysisConfig in its canonical form.
type Config struct {
	canonical []byte
	hash      string
}

func NewConfig(p ConfigParams) (Config, error) {
	if err := p.validate(); err != nil {
		return Config{}, err
	}

	raw, err := canonicaljson.Marshal(p.wire())
	if err != nil {
		return Config{}, ErrInvalidConfig
	}
	sum := sha256.Sum256(raw)

	return Config{canonical: raw, hash: hex.EncodeToString(sum[:])}, nil
}

// ParseConfig reads an InternalAnalysisConfig. A missing, unknown, repeated or null property is refused;
// nothing is defaulted.
func ParseConfig(raw []byte) (Config, error) {
	d := &document{failure: ErrInvalidConfig}
	root := d.object(raw, "schemaVersion", "analysisPeriod", "reviewTimezone", "timezoneDatabaseVersion",
		"outcomeBasis", "fundingTreatment", "eligibleReviewUnitPolicy", "reversalTreatment", "reentryWindow",
		"baselinePolicy", "metricMinimums", "findingMinimums")

	d.fixedNumber(root["schemaVersion"], configSchemaVersion)
	d.fixed(root["outcomeBasis"], outcomeBasis)
	d.fixed(root["fundingTreatment"], fundingTreatment)
	d.fixed(root["eligibleReviewUnitPolicy"], eligibleReviewUnitPolicy)
	d.fixed(root["reversalTreatment"], reversalTreatment)
	d.fixed(root["reentryWindow"], reentryWindow)
	d.fixed(root["baselinePolicy"], baselinePolicy)

	period := d.object(root["analysisPeriod"], "startInclusive", "endExclusive")
	metric := d.object(root["metricMinimums"], "reentryEligibleLosses", "exposurePairs",
		"priorBaselineEpisodes", "holdingWins", "holdingLosses")
	finding := d.object(root["findingMinimums"], "reentryEligibleLosses", "exposurePairs",
		"holdingWins", "holdingLosses")

	params := ConfigParams{
		Period: Period{
			StartInclusive: d.text(period["startInclusive"]),
			EndExclusive:   d.text(period["endExclusive"]),
		},
		ReviewTimezone:          d.text(root["reviewTimezone"]),
		TimezoneDatabaseVersion: d.text(root["timezoneDatabaseVersion"]),
		MetricMinimums: MetricMinimums{
			ReentryEligibleLosses: d.integer(metric["reentryEligibleLosses"]),
			ExposurePairs:         d.integer(metric["exposurePairs"]),
			PriorBaselineEpisodes: d.integer(metric["priorBaselineEpisodes"]),
			HoldingWins:           d.integer(metric["holdingWins"]),
			HoldingLosses:         d.integer(metric["holdingLosses"]),
		},
		FindingMinimums: FindingMinimums{
			ReentryEligibleLosses: d.integer(finding["reentryEligibleLosses"]),
			ExposurePairs:         d.integer(finding["exposurePairs"]),
			HoldingWins:           d.integer(finding["holdingWins"]),
			HoldingLosses:         d.integer(finding["holdingLosses"]),
		},
	}
	if d.err != nil {
		return Config{}, d.err
	}

	return NewConfig(params)
}

// CanonicalJSON is the text analysisConfigHash is computed over.
func (c Config) CanonicalJSON() []byte { return append([]byte(nil), c.canonical...) }

// Hash is analysisConfigHash.
func (c Config) Hash() string { return c.hash }

func (p ConfigParams) validate() error {
	start, startOK := parseInstant(p.Period.StartInclusive)
	end, endOK := parseInstant(p.Period.EndExclusive)
	if !startOK || !endOK || !start.Before(end) {
		return ErrInvalidConfig
	}

	if !ianazone.Valid(p.ReviewTimezone) || p.TimezoneDatabaseVersion == "" {
		return ErrInvalidConfig
	}

	m, f := p.MetricMinimums, p.FindingMinimums
	for _, minimum := range []int64{
		m.ReentryEligibleLosses, m.ExposurePairs, m.PriorBaselineEpisodes, m.HoldingWins, m.HoldingLosses,
		f.ReentryEligibleLosses, f.ExposurePairs, f.HoldingWins, f.HoldingLosses,
	} {
		if minimum < 1 || minimum > canonicaljson.MaxSafeInteger {
			return ErrInvalidConfig
		}
	}

	return nil
}

func parseInstant(text string) (time.Time, bool) {
	if !instant.MatchString(text) {
		return time.Time{}, false
	}
	at, err := time.Parse(time.RFC3339Nano, text)
	return at, err == nil
}

func (p ConfigParams) wire() map[string]any {
	m, f := p.MetricMinimums, p.FindingMinimums
	return map[string]any{
		"schemaVersion": json.Number(configSchemaVersion),
		"analysisPeriod": map[string]any{
			"startInclusive": p.Period.StartInclusive, "endExclusive": p.Period.EndExclusive,
		},
		"reviewTimezone":           p.ReviewTimezone,
		"timezoneDatabaseVersion":  p.TimezoneDatabaseVersion,
		"outcomeBasis":             outcomeBasis,
		"fundingTreatment":         fundingTreatment,
		"eligibleReviewUnitPolicy": eligibleReviewUnitPolicy,
		"reversalTreatment":        reversalTreatment,
		"reentryWindow":            reentryWindow,
		"baselinePolicy":           baselinePolicy,
		"metricMinimums": map[string]any{
			"reentryEligibleLosses": number(m.ReentryEligibleLosses), "exposurePairs": number(m.ExposurePairs),
			"priorBaselineEpisodes": number(m.PriorBaselineEpisodes), "holdingWins": number(m.HoldingWins),
			"holdingLosses": number(m.HoldingLosses),
		},
		"findingMinimums": map[string]any{
			"reentryEligibleLosses": number(f.ReentryEligibleLosses), "exposurePairs": number(f.ExposurePairs),
			"holdingWins": number(f.HoldingWins), "holdingLosses": number(f.HoldingLosses),
		},
	}
}

func number(value int64) json.Number { return json.Number(strconv.FormatInt(value, 10)) }
