package normalizationrun

import (
	"errors"
	"testing"
	"time"
)

const (
	retryRunID  = "22222222-3333-4444-8555-666666666666"
	storedTerms = `[{"instrumentId":"BTCUSDT","instrumentTermsVersion":"TERMS_V1"}]`
)

// storedInput is an admission input whose terms a Worker accepts.
func storedInput() AdmissionInput {
	in := admissionInput()
	in.InstrumentTermsJSON = storedTerms
	return in
}

// previousOf is the row that the admission stored.
func previousOf(a Admission) PreviousRun {
	return PreviousRun{
		ID: a.RunID,
		StoredRun: StoredRun{BookID: admissionInput().BookID, SessionID: admissionInput().SessionID, InputFingerprint: a.InputFingerprint,
			InputJSON: a.InputJSON, IdentityJSON: a.InputIdentityJSON, InstrumentTermsJSON: a.InstrumentTermsJSON},
		LogicalKey: a.LogicalKey, TargetVersionSetJSON: a.TargetVersionSetJSON, DataPolicyVersion: a.DataPolicyVersion,
		Generation: a.Generation, ResultPin: a.ResultPin,
	}
}

func failedRun(t *testing.T, pin ResultPin) (Admission, PreviousRun) {
	t.Helper()
	in := storedInput()
	in.ResultPin = pin
	first, err := NewAdmission(in)
	if err != nil {
		t.Fatal(err)
	}
	return first, previousOf(first)
}

func retryInput() AdmissionInput {
	in := storedInput()
	in.ResultPin = ResultPin{}
	in.RunID, in.DispatchID, in.AttemptToken = retryRunID, "33333333-3333-4444-8555-666666666666", "44444444-3333-4444-8555-666666666666"
	in.Now = in.Now.Add(time.Hour)
	in.Retry.Version, in.Retry.MaxAttempts = "TRADING_NORMALIZATION_RETRY_V2", 2
	in.Delivery.MaxAcceptedPayloadBytes = 1024
	return in
}

func TestARetryKeepsTheInputAndTheResultPairAndTakesTheCurrentPolicies(t *testing.T) {
	for _, pin := range []ResultPin{ResultPinV1, ResultPinV2} {
		first, previous := failedRun(t, pin)
		retried, err := NewRetryAdmission(retryInput(), previous)
		if err != nil {
			t.Fatal(pin, err)
		}

		if retried.RetryOfRunID != first.RunID || retried.RunID != retryRunID || retried.AttemptToken == first.AttemptToken ||
			retried.DispatchID == first.DispatchID || retried.ComputeKey == first.ComputeKey {
			t.Fatalf("a retry is another Run that names the one it follows: %+v", retried)
		}
		if retried.InputFingerprint != first.InputFingerprint || retried.InputIdentityJSON != first.InputIdentityJSON ||
			retried.InputJSON != first.InputJSON || retried.LogicalKey != first.LogicalKey || retried.ResultPin != pin ||
			retried.TargetVersionSetJSON != first.TargetVersionSetJSON || retried.InstrumentTermsJSON != first.InstrumentTermsJSON {
			t.Fatalf("a retry changed what is calculated: %+v", retried)
		}
		if retried.RetryPolicyVersion != "TRADING_NORMALIZATION_RETRY_V2" || retried.DeliveryPolicyJSON == first.DeliveryPolicyJSON ||
			!retried.CreatedAt.After(first.CreatedAt) {
			t.Fatalf("a retry follows the policies in force now: %+v", retried)
		}
	}
}

func TestARetryAcceptsTheKeyOrderOfJSONB(t *testing.T) {
	in := storedInput()
	in.VersionSetJSON = `{"a":"1","bb":"2"}`
	first, err := NewAdmission(in)
	if err != nil {
		t.Fatal(err)
	}
	previous := previousOf(first)
	previous.TargetVersionSetJSON = `{"bb": "2", "a": "1"}`

	next := retryInput()
	next.VersionSetJSON = in.VersionSetJSON
	if _, err := NewRetryAdmission(next, previous); err != nil {
		t.Fatal("the same document in another key order:", err)
	}
}

func TestARetryOfAnotherInputIsRefused(t *testing.T) {
	for name, change := range map[string]func(*AdmissionInput){
		"trade hash":       func(in *AdmissionInput) { in.Trade.SHA256 = sha("d") },
		"position length":  func(in *AdmissionInput) { in.Position.ContentLength++ },
		"artifact":         func(in *AdmissionInput) { in.Trade.ID += 10 },
		"review timezone":  func(in *AdmissionInput) { in.ReviewTimezone = "Asia/Seoul" },
		"version document": func(in *AdmissionInput) { in.VersionSetJSON = `{"versionSetHash":"y"}` },
		"instrument terms": func(in *AdmissionInput) {
			in.InstrumentTermsJSON = `[{"instrumentId":"BTCUSDT","instrumentTermsVersion":"TERMS_V1","tick":"1"}]`
		},
		"data policy":        func(in *AdmissionInput) { in.DataPolicyVersion = "DATA_POLICY_V2" },
		"generation":         func(in *AdmissionInput) { in.Generation++ },
		"owner of the input": func(in *AdmissionInput) { in.SessionID++ },
	} {
		t.Run(name, func(t *testing.T) {
			_, previous := failedRun(t, ResultPinV1)
			in := retryInput()
			change(&in)
			if _, err := NewRetryAdmission(in, previous); !errors.Is(err, ErrInputChanged) {
				t.Fatalf("got %v, want ErrInputChanged", err)
			}
		})
	}
}

func TestADamagedPreviousRunIsNotReportedAsAChangedInput(t *testing.T) {
	for name, change := range map[string]func(*PreviousRun){
		"id":               func(p *PreviousRun) { p.ID = "" },
		"fingerprint":      func(p *PreviousRun) { p.InputFingerprint = sha("d") },
		"logical key":      func(p *PreviousRun) { p.LogicalKey = sha("d") },
		"identity":         func(p *PreviousRun) { p.IdentityJSON = "" },
		"identity content": func(p *PreviousRun) { p.IdentityJSON = `{}` },
		"generation":       func(p *PreviousRun) { p.Generation++ },
		"result pair":      func(p *PreviousRun) { p.ResultPin = ResultPin{SchemaVersion: "V9", HashSpecificationVersion: "V9"} },
		"crossed pair":     func(p *PreviousRun) { p.ResultPin = ResultPinV2 },
		"target text":      func(p *PreviousRun) { p.TargetVersionSetJSON = `{` },
	} {
		t.Run(name, func(t *testing.T) {
			_, previous := failedRun(t, ResultPinV1)
			change(&previous)
			if _, err := NewRetryAdmission(retryInput(), previous); err == nil || errors.Is(err, ErrInputChanged) {
				t.Fatalf("got %v, want an integrity error", err)
			}
		})
	}
}

// The value is Core's hashParts("1234567890", "", "retry"), so either service finds the other's key mapping.
func TestRetryFingerprintMatchesCore(t *testing.T) {
	if got := RetryFingerprint(1234567890); got != "47a5feba0214bc732ee19e06e807ad3714da542f601a009461c3f8022b833138" {
		t.Fatal(got)
	}
	if RetryFingerprint(1) == ValidateFingerprint(1, "") {
		t.Fatal("a retry and a validation share a fingerprint")
	}
}
