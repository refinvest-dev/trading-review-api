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

	for name, tc := range map[string]struct {
		value any
		want  error
	}{"null": {nil, ErrRequestSchema}, "number": {1, ErrRequestSchema}, "empty": {"", ErrInvalidConfig}} {
		document["timezoneDatabaseVersion"] = tc.value
		if _, err := ParseRequestedConfig(encode(t, document), version); !errors.Is(err, tc.want) {
			t.Error(name, err)
		}
	}
}

// leaf replaces one property of the vector config, named by its path.
func leaf(t *testing.T, path string, value any) []byte {
	t.Helper()
	document := vectorDocument(t, "analysisConfig")
	names := strings.Split(path, ".")
	parent := document
	for _, name := range names[:len(names)-1] {
		parent = parent[name].(map[string]any)
	}
	if _, ok := parent[names[len(names)-1]]; !ok {
		t.Fatal("the vector config has no", path)
	}
	parent[names[len(names)-1]] = value
	return encode(t, document)
}

// propertyPaths lists every property of a document, at any depth.
func propertyPaths(value map[string]any, prefix string) map[string]any {
	out := map[string]any{}
	for name, property := range value {
		out[prefix+name] = property
		if child, ok := property.(map[string]any); ok {
			maps.Copy(out, propertyPaths(child, prefix+name+"."))
		}
	}
	return out
}

// ADR-102 request shape: a missing, unknown, repeated or null property and another JSON type are
// ErrRequestSchema, not a config with a bad value.
func TestParseRequestedConfigRefusesAnotherShape(t *testing.T) {
	config := func() map[string]any { return vectorDocument(t, "analysisConfig") }
	version := config()["timezoneDatabaseVersion"].(string)
	cases := shapes(t, config)
	// The one property a request may leave out.
	delete(cases, " without timezoneDatabaseVersion")

	for path, property := range propertyPaths(config(), "") {
		others := map[string]any{"boolean": true, "array": []any{}}
		switch property.(type) {
		case string:
			others["integer"], others["object"] = 1, map[string]any{}
		case float64:
			others["text"], others["object"] = "1", map[string]any{}
			for _, number := range []string{"1.5", "1.0", "1e0", "-1.5"} {
				others[number] = json.RawMessage(number)
			}
		case map[string]any:
			others["integer"], others["text"] = 1, "{}"
		default:
			t.Fatalf("%s has no case: %T", path, property)
		}
		for label, value := range others {
			cases[path+" as "+label] = leaf(t, path, value)
		}
	}

	valid := string(encode(t, config()))
	cases["repeated property"] = []byte(`{"schemaVersion":1,` + valid[1:])
	cases["repeated nested property"] = []byte(strings.Replace(valid, `"metricMinimums":{`,
		`"metricMinimums":{"holdingWins":2,`, 1))
	cases["not an object"] = []byte(`[]`)
	cases["null"] = []byte(`null`)
	cases["empty"] = nil

	for name, raw := range cases {
		if _, err := ParseRequestedConfig(raw, version); !errors.Is(err, ErrRequestSchema) {
			t.Errorf("%s: %v", name, err)
		}
	}
	t.Logf("%d refused configs", len(cases))
}

// ADR-102: a value of the right JSON type that cannot be used is ErrInvalidConfig.
func TestParseRequestedConfigRefusesWhatAValueSays(t *testing.T) {
	config := vectorDocument(t, "analysisConfig")
	version := config["timezoneDatabaseVersion"].(string)
	cases := map[string][]byte{}
	refuse := func(path, label string, value any) { cases[path+" "+label] = leaf(t, path, value) }

	for _, group := range []string{"metricMinimums", "findingMinimums"} {
		for name := range config[group].(map[string]any) {
			for label, number := range map[string]string{"zero": "0", "negative zero": "-0", "negative": "-1",
				"unsafe": "9007199254740992", "beyond int64": "99999999999999999999"} {
				refuse(group+"."+name, label, json.RawMessage(number))
			}
		}
	}
	for _, path := range []string{"outcomeBasis", "fundingTreatment", "eligibleReviewUnitPolicy",
		"reversalTreatment", "reentryWindow", "baselinePolicy"} {
		refuse(path, "other", "OTHER")
	}
	refuse("reentryWindow", "other duration", "PT1H")
	refuse("schemaVersion", "other", 2)
	refuse("schemaVersion", "negative", -1)
	refuse("reviewTimezone", "unknown", "Mars/Olympus")
	refuse("reviewTimezone", "empty", "")
	refuse("timezoneDatabaseVersion", "empty", "")
	refuse("analysisPeriod.startInclusive", "not before the end", "2030-01-01T00:00:00Z")

	for name, raw := range cases {
		if _, err := ParseRequestedConfig(raw, version); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("%s: %v", name, err)
		}
	}
	t.Logf("%d refused configs", len(cases))

	// The shape of the whole config is reported before what a value says, whichever property has which.
	for name, raw := range map[string]string{
		"period precision, then a type": `"reviewTimezone":1`,
		"period precision, then null":   `"reviewTimezone":null`,
	} {
		mixed := strings.Replace(string(requestedPeriod(t, "2025-01-01T00:00:00.1234567Z", "2025-02-01T00:00:00Z")),
			`"reviewTimezone":"`+config["reviewTimezone"].(string)+`"`, raw, 1)
		if _, err := ParseRequestedConfig([]byte(mixed), version); !errors.Is(err, ErrRequestSchema) {
			t.Error(name, err)
		}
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
		if _, err := ParseRequestedConfig(requestedPeriod(t, start, end), ""); !errors.Is(err, ErrRequestSchema) {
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
	if _, err := ParseRequestedConfig(mixed, ""); !errors.Is(err, ErrRequestSchema) {
		t.Error("mixed faults", err)
	}
}
