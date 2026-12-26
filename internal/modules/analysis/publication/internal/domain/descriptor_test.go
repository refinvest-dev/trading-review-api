package domain

import (
	"strings"
	"testing"
	"time"
)

func TestJudgeComparesEveryPinnedValueInOrder(t *testing.T) {
	d := delivered(t)
	d.descriptor.TransportMode, d.descriptor.DeliveryPolicyVersion = "SINGLE_RESOURCE", "ANALYTICS_RESULT_DELIVERY_V1"
	d.descriptor.MediaType, d.descriptor.ContentEncoding = "application/vnd.refinvest.trading-analytics+json", "identity"
	d.descriptor.ByteSize, d.descriptor.PayloadSHA256 = d.expected.MaxPayloadBytes, strings.Repeat("a", 64)
	d.descriptor.ExpiresAt = time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	if got := d.expected.Judge(d.descriptor); got != (Judgement{}) {
		t.Fatalf("a matching descriptor = %+v", got)
	}

	stale := Judgement{Stale: true}
	for _, tc := range []struct {
		name   string
		change func(*Descriptor)
		want   Judgement
	}{
		{"job", func(d *Descriptor) { d.JobID = "x" }, Judgement{Code: CodeInternal}},
		{"logical job", func(d *Descriptor) { d.LogicalJobID = "72" }, Judgement{Code: CodeInternal}},
		{"run", func(d *Descriptor) { d.RunID = "072" }, Judgement{Code: CodeInternal}},
		{"input hash", func(d *Descriptor) { d.InputHash = "x" }, Judgement{Code: CodeInternal}},
		{"input specification", func(d *Descriptor) { d.InputHashSpecification = "x" }, Judgement{Code: CodeInternal}},
		{"config", func(d *Descriptor) { d.ConfigHash = "x" }, Judgement{Code: CodeInternal}},
		{"version set", func(d *Descriptor) {
			d.VersionSet = []byte(strings.Replace(string(d.VersionSet), "sha256:1", "sha256:2", 1))
		}, Judgement{Code: CodeVersionPin}},
		{"unreadable version set", func(d *Descriptor) { d.VersionSet = []byte(`{}`) }, Judgement{Code: CodeVersionPin}},
		{"attempt", func(d *Descriptor) { d.AttemptToken = "attempt-0" }, stale},
		{"deletion generation", func(d *Descriptor) { d.DeletionGeneration = 1 }, stale},
		{"payload", func(d *Descriptor) { d.PayloadID = "x" }, Judgement{Code: CodeInternal}},
		{"result hash", func(d *Descriptor) { d.ResultHash = "x" }, Judgement{Code: CodeInternal}},
		// An older attempt has another payload; that is no defect.
		{"attempt and payload", func(d *Descriptor) { d.AttemptToken, d.PayloadID = "x", "x" }, stale},
		{"result schema", func(d *Descriptor) { d.ResultSchemaVersion = "x" }, Judgement{Code: CodeSchema}},
		{"result V1", func(d *Descriptor) {
			d.ResultSchemaVersion = "TRADING_ANALYTICS_RESULT_SCHEMA_V1"
			d.ResultHashSpecification = "TRADING_ANALYTICS_RESULT_HASH_V1"
		}, Judgement{Code: CodeSchema}},
		{"mixed pair", func(d *Descriptor) {
			d.ResultHashSpecification = "TRADING_ANALYTICS_RESULT_HASH_V1"
		}, Judgement{Code: CodeSchema}},
		{"hash specification", func(d *Descriptor) { d.ResultHashSpecification = "x" }, Judgement{Code: CodeSchema}},
		{"policy", func(d *Descriptor) { d.DeliveryPolicyVersion = "x" }, Judgement{Code: CodeSchema}},
		{"transport", func(d *Descriptor) { d.TransportMode = "x" }, Judgement{Code: CodeSchema}},
		{"media type", func(d *Descriptor) { d.MediaType = "x" }, Judgement{Code: CodeSchema}},
		{"encoding", func(d *Descriptor) { d.ContentEncoding = "gzip" }, Judgement{Code: CodeEncoding}},
		{"size", func(d *Descriptor) { d.ByteSize++ }, Judgement{Code: CodePayloadLimit}},
		{"no size", func(d *Descriptor) { d.ByteSize = 0 }, Judgement{Code: CodeSchema}},
		{"no hash", func(d *Descriptor) { d.PayloadSHA256 = "x" }, Judgement{Code: CodeSchema}},
	} {
		changed := d.descriptor
		tc.change(&changed)
		if got := d.expected.Judge(changed); got != tc.want {
			t.Errorf("%s = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
