package domain

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// vectorDocument reads one object of the fixed vector.
func vectorDocument(t *testing.T, path ...string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("../../input/testdata/input-identity-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	for _, name := range path {
		document = document[name].(map[string]any)
	}
	return document
}

func encode(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// objects lists the path of every object in a document, the document itself first.
func objects(value map[string]any, path []string) [][]string {
	out := [][]string{path}
	for _, name := range slices.Sorted(maps.Keys(value)) {
		if child, ok := value[name].(map[string]any); ok {
			out = append(out, objects(child, append(slices.Clone(path), name))...)
		}
	}
	return out
}

// shapes is every document with one property removed, nulled or added, at any depth.
func shapes(t *testing.T, document func() map[string]any) map[string][]byte {
	t.Helper()
	at := func(root map[string]any, path []string) map[string]any {
		for _, name := range path {
			root = root[name].(map[string]any)
		}
		return root
	}

	out := map[string][]byte{}
	for _, path := range objects(document(), nil) {
		prefix := strings.Join(path, ".")
		for name := range at(document(), path) {
			removed, nulled := document(), document()
			delete(at(removed, path), name)
			at(nulled, path)[name] = nil
			out[prefix+" without "+name] = encode(t, removed)
			out[prefix+" null "+name] = encode(t, nulled)
		}
		extra := document()
		at(extra, path)["unknown"] = "x"
		out[prefix+" with an unknown property"] = encode(t, extra)
	}
	return out
}

// F1-A02: a config with a missing, unknown or null property, a minimum of zero or less, or a wrong period,
// timezone or enum is refused.
func TestParseConfigRefusesEveryOtherShape(t *testing.T) {
	config := func() map[string]any { return vectorDocument(t, "analysisConfig") }
	if _, err := ParseConfig(encode(t, config())); err != nil {
		t.Fatal("the vector config:", err)
	}
	cases := shapes(t, config)

	with := func(name string, edit func(map[string]any)) {
		document := config()
		edit(document)
		cases[name] = encode(t, document)
	}
	for _, group := range []string{"metricMinimums", "findingMinimums"} {
		for field := range config()[group].(map[string]any) {
			for label, value := range map[string]any{"zero": 0, "negative": -1, "fraction": 1.5, "text": "1",
				"unsafe": json.Number("9007199254740992")} {
				with(group+" "+field+" "+label, func(d map[string]any) { d[group].(map[string]any)[field] = value })
			}
		}
	}
	for label, period := range map[string][2]string{
		"empty":        {"2025-01-01T00:00:00Z", "2025-01-01T00:00:00Z"},
		"reversed":     {"2025-02-01T00:00:00Z", "2025-01-01T00:00:00Z"},
		"offset":       {"2025-01-01T09:00:00+09:00", "2025-02-01T00:00:00Z"},
		"no zone":      {"2025-01-01T00:00:00", "2025-02-01T00:00:00Z"},
		"no such day":  {"2025-01-01T00:00:00Z", "2025-02-30T00:00:00Z"},
		"nanoseconds":  {"2025-01-01T00:00:00.0000001Z", "2025-02-01T00:00:00Z"},
		"trailing 0":   {"2025-01-01T00:00:00.10Z", "2025-02-01T00:00:00Z"},
		"date only":    {"2025-01-01", "2025-02-01"},
		"empty string": {"", ""},
	} {
		with("period "+label, func(d map[string]any) {
			d["analysisPeriod"] = map[string]any{"startInclusive": period[0], "endExclusive": period[1]}
		})
	}
	for _, zone := range []string{"", "Mars/Olympus", "+09:00", "utc", "Asia/Seoul "} {
		with("timezone "+zone, func(d map[string]any) { d["reviewTimezone"] = zone })
	}
	with("timezone database empty", func(d map[string]any) { d["timezoneDatabaseVersion"] = "" })
	with("schema version 2", func(d map[string]any) { d["schemaVersion"] = 2 })
	with("schema version text", func(d map[string]any) { d["schemaVersion"] = "1" })
	for _, field := range []string{"outcomeBasis", "fundingTreatment", "eligibleReviewUnitPolicy",
		"reversalTreatment", "reentryWindow", "baselinePolicy"} {
		with("enum "+field, func(d map[string]any) { d[field] = "OTHER" })
	}
	valid := string(encode(t, config()))
	cases["repeated property"] = []byte(`{"schemaVersion":1,` + valid[1:])
	cases["trailing value"] = []byte(valid + `{}`)
	cases["not an object"] = []byte(`[]`)
	cases["empty"] = nil

	for name, raw := range cases {
		if _, err := ParseConfig(raw); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("%s: %v", name, err)
		}
	}
	t.Logf("%d refused configs", len(cases))
}

func TestParseVersionSetRefusesEveryOtherShape(t *testing.T) {
	versions := func() map[string]any { return vectorDocument(t, "inputIdentity", "targetVersionSet") }
	if _, err := ParseVersionSet(encode(t, versions())); err != nil {
		t.Fatal("the vector version set:", err)
	}
	cases := shapes(t, versions)
	for name, edit := range map[string]func(map[string]any){
		"finding rules":   func(d map[string]any) { d["findingRuleSetVersion"] = "OTHER" },
		"config version":  func(d map[string]any) { d["analysisConfigVersion"] = "OTHER" },
		"hash uppercase":  func(d map[string]any) { d["versionSetHash"] = strings.Repeat("A", 64) },
		"hash short":      func(d map[string]any) { d["versionSetHash"] = "22" },
		"digest empty":    func(d map[string]any) { d["implementationDigest"] = "" },
		"evidence number": func(d map[string]any) { d["evidenceSchemaVersion"] = 1 },
	} {
		document := versions()
		edit(document)
		cases[name] = encode(t, document)
	}

	for name, raw := range cases {
		if _, err := ParseVersionSet(raw); !errors.Is(err, ErrInvalidVersionSet) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// An admission request may leave out timezoneDatabaseVersion and nothing else (ADR-102).
func TestParseRequestedConfigFillsOnlyTheTimezoneDatabaseVersion(t *testing.T) {
	document := vectorDocument(t, "analysisConfig")
	stated, err := ParseRequestedConfig(encode(t, document), "other")
	if err != nil || stated.TimezoneDatabaseVersion() != document["timezoneDatabaseVersion"] {
		t.Fatal("a stated value was replaced", err)
	}

	version := document["timezoneDatabaseVersion"].(string)
	delete(document, "timezoneDatabaseVersion")
	filled, err := ParseRequestedConfig(encode(t, document), version)
	if err != nil || filled.Hash() != stated.Hash() || filled.TimezoneDatabaseVersion() != version {
		t.Fatal("an omitted value changed the config", err)
	}

	for name, value := range map[string]any{"null": nil, "empty": "", "number": 1} {
		document["timezoneDatabaseVersion"] = value
		if _, err := ParseRequestedConfig(encode(t, document), version); !errors.Is(err, ErrInvalidConfig) {
			t.Error(name, err)
		}
	}
	delete(document, "timezoneDatabaseVersion")
	delete(document, "reviewTimezone")
	if _, err := ParseRequestedConfig(encode(t, document), version); !errors.Is(err, ErrInvalidConfig) {
		t.Error("a missing property was accepted", err)
	}
	document["reviewTimezone"], document["extra"] = "UTC", true
	if _, err := ParseRequestedConfig(encode(t, document), version); !errors.Is(err, ErrInvalidConfig) {
		t.Error("an unknown property was accepted", err)
	}
}

// requestedPeriod is the vector config with the given period ends.
func requestedPeriod(t *testing.T, start, end any) []byte {
	t.Helper()
	document := vectorDocument(t, "analysisConfig")
	document["analysisPeriod"] = map[string]any{"startInclusive": start, "endExclusive": end}
	return encode(t, document)
}

// ADR-102 period notation: a request may use any offset, and the config holds the canonical UTC spelling.
func TestParseRequestedConfigNormalizesThePeriod(t *testing.T) {
	const end = "2025-02-01T00:00:00Z"
	for stated, canonical := range map[string]string{
		"2025-01-01T00:00:00Z":             "2025-01-01T00:00:00Z",
		"2025-01-01T09:00:00+09:00":        "2025-01-01T00:00:00Z",
		"2025-01-01T00:00:00.000Z":         "2025-01-01T00:00:00Z",
		"2025-01-01T00:00:00+00:00":        "2025-01-01T00:00:00Z",
		"2025-01-01T00:00:00.100000Z":      "2025-01-01T00:00:00.1Z",
		"2025-01-01T00:59:59.5-01:00":      "2025-01-01T01:59:59.5Z",
		"2024-12-31T23:30:00.123456-00:30": "2025-01-01T00:00:00.123456Z",
	} {
		got, err := ParseRequestedConfig(requestedPeriod(t, stated, "2025-02-01T09:00:00+09:00"), "")
		want, wantErr := ParseConfig(requestedPeriod(t, canonical, end))
		if err != nil || wantErr != nil || got.Hash() != want.Hash() ||
			string(got.CanonicalJSON()) != string(want.CanonicalJSON()) {
			t.Error(stated, "is not", canonical, err, wantErr)
		}
	}

	for name, start := range map[string]any{
		"no offset": "2025-01-01T00:00:00", "date only": "2025-01-01", "empty": "",
		"lower t": "2025-01-01t00:00:00Z", "lower z": "2025-01-01T00:00:00z", "space": "2025-01-01 00:00:00Z",
		"unknown offset": "2025-01-01T00:00:00-00:00", "offset without colon": "2025-01-01T00:00:00+0900",
		"offset hour": "2025-01-01T00:00:00+24:00", "offset minute": "2025-01-01T00:00:00+09:60",
		"hour": "2025-01-01T24:00:00Z", "second": "2025-01-01T00:00:61Z", "no such day": "2025-02-30T00:00:00Z",
		"comma": "2025-01-01T00:00:00,5Z", "bare point": "2025-01-01T00:00:00.Z",
		"number": 1735689600, "null": nil,
	} {
		if _, err := ParseRequestedConfig(requestedPeriod(t, start, end), ""); !errors.Is(err, ErrRequestNotation) {
			t.Error(name, err)
		}
	}

	for name, period := range map[string][2]string{
		"seven digits":      {"2025-01-01T00:00:00.1234567Z", end},
		"seven zeros":       {"2025-01-01T00:00:00.0000000Z", end},
		"leap second":       {"2016-12-31T23:59:60Z", end},
		"year zero":         {"0001-01-01T00:00:00+00:01", end},
		"year ten thousand": {"2025-01-01T00:00:00Z", "9999-12-31T23:59:00-00:01"},
		"empty":             {"2025-02-01T09:00:00+09:00", end},
		"reversed":          {"2025-03-01T00:00:00Z", end},
	} {
		_, err := ParseRequestedConfig(requestedPeriod(t, period[0], period[1]), "")
		if !errors.Is(err, ErrInvalidConfig) {
			t.Error(name, err)
		}
	}

	// A notation fault is reported before what the other end says.
	mixed := requestedPeriod(t, "2025-01-01T00:00:00.1234567Z", "2025-02-01")
	if _, err := ParseRequestedConfig(mixed, ""); !errors.Is(err, ErrRequestNotation) {
		t.Error("mixed faults", err)
	}
}
