// Package domain owns what the Analysis features share: the AnalysisConfig and the target VersionSet
// of ADR-069 with their hashes, and the admitted AnalysisRun with its identity (ADR-102). It has no
// SQL, HTTP or clock.
package domain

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
	ErrInvalidConfig = errors.New("invalid analysis config")
	// ErrRequestSchema is the config of an admission request that is not written as the public schema
	// requires: a missing, unknown, repeated or null property, another JSON type, or the notation of a period
	// end.
	ErrRequestSchema     = errors.New("analysis config does not follow the request schema")
	ErrInvalidVersionSet = errors.New("invalid analytics version set")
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

// requestedInstant is the RFC 3339 date-time an admission request may state: the offset is required, T and Z
// are upper case and -00:00, the unknown offset, is not one. The groups are the date, the second and the
// fraction.
var requestedInstant = regexp.MustCompile(`^([0-9]{4}-[0-9]{2}-[0-9]{2})T(?:[01][0-9]|2[0-3]):[0-5][0-9]:` +
	`([0-5][0-9]|60)(\.[0-9]+)?(?:Z|\+(?:[01][0-9]|2[0-3]):[0-5][0-9]|` +
	`-(?:00:(?:0[1-9]|[1-5][0-9])|(?:0[1-9]|1[0-9]|2[0-3]):[0-5][0-9]))$`)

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
	canonical        []byte
	hash             string
	timezoneDatabase string
	start, end       time.Time
}

func NewConfig(p ConfigParams) (Config, error) {
	start, end, err := p.Period.instants()
	if err != nil {
		return Config{}, err
	}
	if err := p.validate(); err != nil {
		return Config{}, err
	}

	raw, err := canonicaljson.Marshal(p.wire())
	if err != nil {
		return Config{}, ErrInvalidConfig
	}
	sum := sha256.Sum256(raw)

	return Config{
		canonical: raw, hash: hex.EncodeToString(sum[:]), timezoneDatabase: p.TimezoneDatabaseVersion,
		start: start, end: end,
	}, nil
}

// configNames are the properties of an InternalAnalysisConfig without timezoneDatabaseVersion.
var configNames = []string{"schemaVersion", "analysisPeriod", "reviewTimezone", "outcomeBasis", "fundingTreatment",
	"eligibleReviewUnitPolicy", "reversalTreatment", "reentryWindow", "baselinePolicy", "metricMinimums",
	"findingMinimums"}

// ParseConfig reads an InternalAnalysisConfig. A missing, unknown, repeated or null property is refused;
// nothing is defaulted.
func ParseConfig(raw []byte) (Config, error) {
	d := &document{failure: ErrInvalidConfig}
	root := d.object(raw, append([]string{"timezoneDatabaseVersion"}, configNames...)...)

	return parseConfig(d, root, d.text(root["timezoneDatabaseVersion"]))
}

// ParseRequestedConfig reads the config of an admission request (ADR-102). Only timezoneDatabaseVersion
// may be omitted; it then takes the given value. Null is not an omission. The period ends may be written
// with any offset and are converted to the canonical UTC spelling. The whole schema of the request is
// checked, as ErrRequestSchema, before what any value says, as ErrInvalidConfig.
func ParseRequestedConfig(raw []byte, timezoneDatabaseVersion string) (Config, error) {
	root, err := requestedProperties(raw)
	if err != nil {
		return Config{}, err
	}

	d := &document{failure: ErrInvalidConfig}
	if stated, ok := root["timezoneDatabaseVersion"]; ok {
		timezoneDatabaseVersion = d.text(stated)
	}
	period, err := normalizePeriod(root["analysisPeriod"])
	if err != nil {
		return Config{}, err
	}
	root["analysisPeriod"] = period

	return parseConfig(d, root, timezoneDatabaseVersion)
}

// The properties of the objects inside a config.
var (
	periodNames        = []string{"startInclusive", "endExclusive"}
	metricMinimumNames = []string{"reentryEligibleLosses", "exposurePairs", "priorBaselineEpisodes",
		"holdingWins", "holdingLosses"}
	findingMinimumNames = []string{"reentryEligibleLosses", "exposurePairs", "holdingWins", "holdingLosses"}
)

// requestedProperties reads a requested config only as far as the public schema types it: the properties of
// every object and the JSON type of every value. What a value says is not looked at.
func requestedProperties(raw []byte) (map[string]json.RawMessage, error) {
	d := &document{failure: ErrRequestSchema}
	root := d.objectWithOptional(raw, "timezoneDatabaseVersion", configNames...)

	d.integerType(root["schemaVersion"])
	for _, name := range []string{"reviewTimezone", "outcomeBasis", "fundingTreatment", "eligibleReviewUnitPolicy",
		"reversalTreatment", "reentryWindow", "baselinePolicy"} {
		d.text(root[name])
	}
	if stated, ok := root["timezoneDatabaseVersion"]; ok {
		d.text(stated)
	}

	period := d.object(root["analysisPeriod"], periodNames...)
	for _, name := range periodNames {
		d.text(period[name])
	}
	metric := d.object(root["metricMinimums"], metricMinimumNames...)
	for _, name := range metricMinimumNames {
		d.integerType(metric[name])
	}
	finding := d.object(root["findingMinimums"], findingMinimumNames...)
	for _, name := range findingMinimumNames {
		d.integerType(finding[name])
	}

	return root, d.err
}

// normalizePeriod rewrites the period of a request in the canonical spelling. The notation of both ends is
// checked before what they say, and nothing is rounded or truncated.
func normalizePeriod(raw json.RawMessage) (json.RawMessage, error) {
	d := &document{failure: ErrRequestSchema}
	period := d.object(raw, periodNames...)

	var stated [2][]string
	for i, name := range periodNames {
		stated[i] = requestedInstant.FindStringSubmatch(d.text(period[name]))
		if d.err != nil || stated[i] == nil {
			return nil, ErrRequestSchema
		}
		if _, err := time.Parse(time.DateOnly, stated[i][1]); err != nil {
			return nil, ErrRequestSchema
		}
	}

	canonical := map[string]any{}
	for i, name := range periodNames {
		text, second, fraction := stated[i][0], stated[i][2], stated[i][3]
		if second == "60" || len(fraction) > len(".000000") {
			return nil, ErrInvalidConfig
		}

		at, err := time.Parse(time.RFC3339Nano, text)
		if err != nil {
			return nil, ErrInvalidConfig
		}
		at = at.UTC()
		if at.Year() < 1 || at.Year() > 9999 {
			return nil, ErrInvalidConfig
		}
		canonical[name] = at.Format(time.RFC3339Nano)
	}

	out, err := canonicaljson.Marshal(canonical)
	if err != nil {
		return nil, ErrInvalidConfig
	}

	return out, nil
}

func parseConfig(d *document, root map[string]json.RawMessage, timezoneDatabaseVersion string) (Config, error) {

	d.fixedNumber(root["schemaVersion"], configSchemaVersion)
	d.fixed(root["outcomeBasis"], outcomeBasis)
	d.fixed(root["fundingTreatment"], fundingTreatment)
	d.fixed(root["eligibleReviewUnitPolicy"], eligibleReviewUnitPolicy)
	d.fixed(root["reversalTreatment"], reversalTreatment)
	d.fixed(root["reentryWindow"], reentryWindow)
	d.fixed(root["baselinePolicy"], baselinePolicy)

	period := d.object(root["analysisPeriod"], periodNames...)
	metric := d.object(root["metricMinimums"], metricMinimumNames...)
	finding := d.object(root["findingMinimums"], findingMinimumNames...)

	params := ConfigParams{
		Period: Period{
			StartInclusive: d.text(period["startInclusive"]),
			EndExclusive:   d.text(period["endExclusive"]),
		},
		ReviewTimezone:          d.text(root["reviewTimezone"]),
		TimezoneDatabaseVersion: timezoneDatabaseVersion,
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

// TimezoneDatabaseVersion is the tzdb version the config is pinned to.
func (c Config) TimezoneDatabaseVersion() string { return c.timezoneDatabase }

// Period is the analysis period. Its start belongs to it and its end does not.
func (c Config) Period() (start, end time.Time) { return c.start, c.end }

func (p Period) instants() (start, end time.Time, err error) {
	start, startOK := parseInstant(p.StartInclusive)
	end, endOK := parseInstant(p.EndExclusive)
	if !startOK || !endOK || !start.Before(end) {
		return time.Time{}, time.Time{}, ErrInvalidConfig
	}

	return start, end, nil
}

func (p ConfigParams) validate() error {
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
			"reentryEligibleLosses": Number(m.ReentryEligibleLosses), "exposurePairs": Number(m.ExposurePairs),
			"priorBaselineEpisodes": Number(m.PriorBaselineEpisodes), "holdingWins": Number(m.HoldingWins),
			"holdingLosses": Number(m.HoldingLosses),
		},
		"findingMinimums": map[string]any{
			"reentryEligibleLosses": Number(f.ReentryEligibleLosses), "exposurePairs": Number(f.ExposurePairs),
			"holdingWins": Number(f.HoldingWins), "holdingLosses": Number(f.HoldingLosses),
		},
	}
}

// Number is the canonical JSON form of an integer of an analysis document.
func Number(value int64) json.Number { return json.Number(strconv.FormatInt(value, 10)) }
