package normalizationrun

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func admissionInput() AdmissionInput {
	return AdmissionInput{
		Owner: 7, BookID: 1000000000000000001, SessionID: 1000000000000000002,
		Venue: "BINANCE", ProductFamily: "LINEAR_PERPETUAL", SettlementAsset: "USDT", PositionMode: "ONE_WAY",
		SourceTimezone: "Asia/Seoul", ReviewTimezone: "UTC",
		Trade:    ArtifactInput{ID: 1000000000000000003, Role: "TRADE_HISTORY", SHA256: sha("a"), ContentLength: 100, MediaType: "text/csv", Dialect: "AUTO"},
		Position: ArtifactInput{ID: 1000000000000000004, Role: "POSITION_HISTORY", SHA256: sha("b"), ContentLength: 101, MediaType: "text/csv", Dialect: "BINANCE_USDS_POSITION_HISTORY_V1"},
		Versions: typedVersions(), VersionSetJSON: `{"versionSetHash":"x"}`, InstrumentTermsJSON: `[]`,
		DataPolicyVersion: "DATA_POLICY_V1", ResultPin: ResultPinV1, Generation: 0,
		Retry: RetryPolicy{Version: "TRADING_NORMALIZATION_RETRY_V1", MaxAttempts: 5, MaxElapsed: 30 * time.Minute,
			InitialDelay: 2 * time.Second, MaxDelay: time.Minute, Jitter: "FULL_JITTER"},
		Delivery:     DeliveryPolicy{MaxAcceptedPayloadBytes: 52428800},
		RunID:        vectorRunID,
		DispatchID:   "99999999-8888-4777-8666-555555555555",
		AttemptToken: vectorToken,
		Now:          time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC),
	}
}

func TestAdmissionPinsTheInitialRun(t *testing.T) {
	admission, err := NewAdmission(admissionInput())
	if err != nil {
		t.Fatal(err)
	}
	identity, _ := NewIdentity(typedInput())
	logical, _ := LogicalKey(7, identity.InputSetHash(), 0, ResultPinV1)
	compute, _ := ComputeKey(vectorRunID, logical, vectorToken, sha("e"), 0)
	if admission.InputFingerprint != identity.InputSetHash() || admission.LogicalKey != logical || admission.ComputeKey != compute ||
		admission.InputIdentityJSON != identity.CanonicalJSON() || admission.ResultPin != ResultPinV1 {
		t.Fatalf("admission keys do not follow the identity: %+v", admission)
	}
	if admission.TargetVersionSetJSON != `{"versionSetHash":"x"}` || admission.InstrumentTermsJSON != `[]` || admission.Generation != 0 {
		t.Fatal("the stored version text and terms must be kept verbatim")
	}
	if admission.RetryPolicyJSON != `{"initialDelay":"PT2S","jitter":"FULL_JITTER","maxAttempts":5,"maxDelay":"PT1M","maxElapsedTime":"PT30M","policyVersion":"TRADING_NORMALIZATION_RETRY_V1"}` {
		t.Fatalf("retry policy JSON: %s", admission.RetryPolicyJSON)
	}
	if admission.DeliveryPolicyJSON != `{"acceptedContentEncodings":["identity"],"maxAcceptedPayloadBytes":52428800,"mode":"SINGLE_RESOURCE","policyVersion":"RESULT_DELIVERY_V1"}` {
		t.Fatalf("delivery policy JSON: %s", admission.DeliveryPolicyJSON)
	}
}

func TestInputJSONKeepsArtifactIDsNumeric(t *testing.T) {
	admission, _ := NewAdmission(admissionInput())
	var parsed struct {
		Artifacts []struct {
			ArtifactID json.Number `json:"artifactId"`
			Role       string      `json:"role"`
		} `json:"artifacts"`
		Venue string `json:"venue"`
	}
	decoder := json.NewDecoder(strings.NewReader(admission.InputJSON))
	decoder.UseNumber()
	if err := decoder.Decode(&parsed); err != nil || len(parsed.Artifacts) != 2 ||
		parsed.Artifacts[0].Role != "TRADE_HISTORY" || parsed.Artifacts[1].Role != "POSITION_HISTORY" ||
		parsed.Artifacts[0].ArtifactID.String() != "1000000000000000003" || parsed.Venue != "BINANCE" {
		t.Fatalf("input JSON: %s %v", admission.InputJSON, err)
	}
	if strings.Contains(admission.InputJSON, `"artifactId":"`) || !strings.Contains(admission.InputIdentityJSON, `"artifactId":"1000000000000000003"`) {
		t.Fatal("input_json uses a number and the identity uses a string")
	}
}

func TestAdmissionRejectsInvalidInput(t *testing.T) {
	for name, change := range map[string]func(*AdmissionInput){
		"owner":          func(i *AdmissionInput) { i.Owner = 0 },
		"generation":     func(i *AdmissionInput) { i.Generation = -1 },
		"no clock":       func(i *AdmissionInput) { i.Now = time.Time{} },
		"run id":         func(i *AdmissionInput) { i.RunID = "x" },
		"same ids":       func(i *AdmissionInput) { i.DispatchID = i.RunID },
		"role":           func(i *AdmissionInput) { i.Trade.Role = "POSITION_HISTORY" },
		"length":         func(i *AdmissionInput) { i.Position.ContentLength = 0 },
		"media type":     func(i *AdmissionInput) { i.Trade.MediaType = "" },
		"dialect":        func(i *AdmissionInput) { i.Position.Dialect = "" },
		"version text":   func(i *AdmissionInput) { i.VersionSetJSON = "" },
		"terms":          func(i *AdmissionInput) { i.InstrumentTermsJSON = "" },
		"data policy":    func(i *AdmissionInput) { i.DataPolicyVersion = "" },
		"retry attempts": func(i *AdmissionInput) { i.Retry.MaxAttempts = 0 },
		"retry jitter":   func(i *AdmissionInput) { i.Retry.Jitter = "RANDOM" },
		"retry order":    func(i *AdmissionInput) { i.Retry.MaxDelay = time.Second },
		"sub second":     func(i *AdmissionInput) { i.Retry.InitialDelay = 1500 * time.Millisecond },
		"delivery":       func(i *AdmissionInput) { i.Delivery.MaxAcceptedPayloadBytes = 0 },
		"unsupported":    func(i *AdmissionInput) { i.PositionMode = "HEDGE" },
	} {
		input := admissionInput()
		change(&input)
		if _, err := NewAdmission(input); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestISODurationMatchesJava(t *testing.T) {
	for duration, want := range map[time.Duration]string{
		2 * time.Second: "PT2S", time.Minute: "PT1M", 30 * time.Minute: "PT30M", time.Hour: "PT1H",
		90 * time.Minute: "PT1H30M", 3661 * time.Second: "PT1H1M1S", 25 * time.Hour: "PT25H", 0: "PT0S",
	} {
		if got := isoDuration(duration); got != want {
			t.Errorf("%v formatted as %s, want %s", duration, got, want)
		}
	}
}

func TestCanonicalTextNormalizesAndIsStrict(t *testing.T) {
	got, err := CanonicalText(` { "b" : ["x", 12, -0], "a" : {"é":"é\u0001"} } `)
	if err != nil || got != "{\"a\":{\"é\":\"é\\u0001\"},\"b\":[\"x\",12,0]}" {
		t.Fatalf("canonical text: %q %v", got, err)
	}
	same, _ := CanonicalText(`{"a":{"é":"é\u0001"},"b":["x",12,0]}`)
	if same != got {
		t.Fatal("whitespace, escapes and key order must not change the canonical text")
	}
	for name, raw := range map[string]string{
		"duplicate": `{"a":"1","a":"2"}`, "nested duplicate": `{"a":{"b":"1","b":"2"}}`, "float": `{"a":1.5}`, "exponent": `{"a":1e2}`,
		"bool": `{"a":true}`, "null": `{"a":null}`, "trailing": `{"a":"1"} {}`, "empty": ``, "bare": `x`,
		"bom": "\xef\xbb\xbf{}", "invalid utf-8": "{\"a\":\"\xff\"}", "replacement": "{\"a\":\"�\"}",
		"lone surrogate": `{"a":"\ud800"}`, "overflow": `{"a":9223372036854775808}`,
		"deep": strings.Repeat(`{"a":`, 17) + `"x"` + strings.Repeat(`}`, 17),
	} {
		if _, err := CanonicalText(raw); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	field, err := CanonicalField(`{"schema":"v1","instruments":[{"p":2,"a":"x"}]}`, "instruments")
	if err != nil || field != `[{"a":"x","p":2}]` {
		t.Fatalf("canonical field: %q %v", field, err)
	}
	if _, err := CanonicalField(`{"a":"1"}`, "instruments"); err == nil {
		t.Fatal("a missing field was accepted")
	}
	if _, err := CanonicalField(`[]`, "instruments"); err == nil {
		t.Fatal("a non-object document was accepted")
	}
}

func TestAdmissionKeysFollowTheResultPair(t *testing.T) {
	v1, _ := NewAdmission(admissionInput())
	input := admissionInput()
	input.ResultPin = ResultPinV2
	v2, err := NewAdmission(input)
	if err != nil || v2.ResultPin != ResultPinV2 || v2.LogicalKey == v1.LogicalKey || v2.ComputeKey == v1.ComputeKey ||
		v2.InputFingerprint != v1.InputFingerprint || v2.InputJSON != v1.InputJSON {
		t.Fatalf("V2 admission: %v %+v", err, v2)
	}
	for _, pin := range []ResultPin{{}, {SchemaVersion: ResultPinV2.SchemaVersion,
		HashSpecificationVersion: ResultPinV1.HashSpecificationVersion}} {
		input.ResultPin = pin
		if _, err := NewAdmission(input); err == nil {
			t.Errorf("accepted pair %+v", pin)
		}
	}
}
