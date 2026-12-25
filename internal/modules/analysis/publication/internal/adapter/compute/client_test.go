package compute

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	result "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/port"
)

const hash = "00000000000000000000000000000000000000000000000000000000000000aa"

func document200() map[string]any {
	return map[string]any{
		"jobId": "job", "coreLogicalJobId": "1", "coreAnalysisRunId": "1", "payloadId": "payload",
		"transportMode": "SINGLE_RESOURCE", "resultDeliveryPolicyVersion": "ANALYTICS_RESULT_DELIVERY_V1",
		"mediaType": "application/vnd.refinvest.trading-analytics+json", "contentEncoding": "identity",
		"byteSize": 10, "payloadSha256": hash, "attemptToken": "attempt", "deletionGeneration": 0, "inputHash": hash,
		"inputHashSpecificationVersion": "TRADING_ANALYTICS_INPUT_HASH_V1", "analysisConfigHash": hash,
		"targetVersionSet": map[string]any{}, "resultSchemaVersion": "TRADING_ANALYTICS_RESULT_SCHEMA_V1",
		"resultHashSpecificationVersion": "TRADING_ANALYTICS_RESULT_HASH_V1",
		"counts":                         map[string]any{"metricCount": 3}, "sectionDigests": []any{}, "evidenceHash": hash,
		"resultHash": hash, "createdAt": "2026-12-25T00:00:00Z", "expiresAt": "2026-12-26T00:00:00Z",
	}
}

func TestDescriptorTakesOnlyWhatItsSchemaAllows(t *testing.T) {
	read := func(document map[string]any) (result.Descriptor, bool) {
		raw, err := json.Marshal(document)
		if err != nil {
			t.Fatal(err)
		}
		return described(raw)
	}
	d, ok := read(document200())
	if !ok || d.JobID != "job" || d.ByteSize != 10 || d.Counts.(map[string]any)["metricCount"] != json.Number("3") ||
		!d.ExpiresAt.Equal(time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("descriptor = %+v, %v", d, ok)
	}

	for name := range document200() {
		// A size of zero is judged with the other values.
		if name == "byteSize" {
			continue
		}
		lacking := document200()
		delete(lacking, name)
		if _, ok := read(lacking); ok {
			t.Error("accepted without", name)
		}
	}
	for name, value := range map[string]any{
		"extra": "x", "byteSize": "10", "payloadId": strings.Repeat("p", 161), "jobId": "a\x00", "counts": 1.5,
		"expiresAt": "tomorrow",
	} {
		changed := maps.Clone(document200())
		changed[name] = value
		if _, ok := read(changed); ok {
			t.Error("accepted", name, value)
		}
	}
}

func TestRefusalTellsComputesAnswersFromForeignOnes(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   port.Outcome
	}{
		{401, "", port.Refused}, {403, "", port.Refused}, {405, "", port.Refused},
		{404, "", port.Refused}, {404, `{"code":"NOT_FOUND"}`, port.Refused},
		{404, `{"code":"JOB_NOT_FOUND"}`, port.Unknown}, {404, `{"code":"PAYLOAD_NOT_FOUND"}`, port.Unknown},
		{404, `{"code":"RESULT_PAYLOAD_EXPIRED"}`, port.Expired}, {410, `{"code":"RESULT_PAYLOAD_EXPIRED"}`, port.Expired},
		{409, `{"code":"RESULT_NOT_AVAILABLE"}`, port.Unknown}, {409, `{"code":"OTHER"}`, port.Unavailable},
		{410, "", port.Unavailable}, {302, "", port.Unavailable}, {429, "", port.Unavailable}, {503, "", port.Unavailable},
	} {
		got, _ := refusal(&http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body)),
			Header: http.Header{"Content-Type": {"application/json"}}})
		if got != tc.want {
			t.Errorf("%d %s = %v, want %v", tc.status, tc.body, got, tc.want)
		}
	}
}

func TestTransferJudgesTheBytesThatArrive(t *testing.T) {
	payload := bytes.Repeat([]byte("0123456789"), 20_000)
	sum := sha256.Sum256(payload)
	right := port.Download{PayloadID: "p", Size: int64(len(payload)), SHA256: hex.EncodeToString(sum[:]),
		Maximum: int64(len(payload))}
	broken := errors.New("broken")

	for _, tc := range []struct {
		name   string
		body   io.Reader
		change func(*port.Download)
		sink   io.Writer
		want   port.Transfer
	}{
		{name: "whole", body: iotest.HalfReader(bytes.NewReader(payload)), want: port.Transfer{Outcome: port.Received}},
		{name: "short", body: bytes.NewReader(payload[1:]),
			want: port.Transfer{Outcome: port.Mismatched, Code: result.CodePayloadLength}},
		{name: "long", body: io.MultiReader(bytes.NewReader(payload), strings.NewReader("x")),
			change: func(d *port.Download) { d.Maximum++ },
			want:   port.Transfer{Outcome: port.Mismatched, Code: result.CodePayloadLength}},
		{name: "beyond the maximum", body: io.MultiReader(bytes.NewReader(payload), strings.NewReader("x")),
			want: port.Transfer{Outcome: port.Rejected, Code: result.CodePayloadLimit}},
		{name: "other bytes", body: bytes.NewReader(payload), change: func(d *port.Download) { d.SHA256 = hash },
			want: port.Transfer{Outcome: port.Mismatched, Code: result.CodePayloadHash}},
		{name: "interrupted", body: io.MultiReader(bytes.NewReader(payload[:9]), iotest.ErrReader(io.ErrUnexpectedEOF)),
			want: port.Transfer{Outcome: port.Unavailable}},
		{name: "full disk", body: bytes.NewReader(payload), sink: refusingWriter{broken},
			want: port.Transfer{Outcome: port.Unavailable}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			download := right
			if tc.change != nil {
				tc.change(&download)
			}
			var got bytes.Buffer
			sink := tc.sink
			if sink == nil {
				sink = &got
			}
			if transfer := transfer(tc.body, download, sink); transfer != tc.want {
				t.Fatalf("%+v, want %+v", transfer, tc.want)
			}
			if tc.want.Outcome == port.Received && !bytes.Equal(got.Bytes(), payload) {
				t.Fatal("the sink holds other bytes")
			}
		})
	}
}

type refusingWriter struct{ err error }

func (w refusingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestClientSettingsAndPathSegments(t *testing.T) {
	right := Options{Origin: "https://compute.internal", Timeout: time.Second, TransferTimeout: time.Minute,
		Credential: func(context.Context) (string, error) { return "key", nil }}
	client, err := New(right)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	var asked []*url.URL
	client.http.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		asked = append(asked, r.URL)
		return nil, errors.New("not sent")
	})
	for _, id := range []string{"", ".", ".."} {
		client.Descriptor(t.Context(), id)
		client.Payload(t.Context(), port.Download{PayloadID: id}, io.Discard)
	}
	if len(asked) != 0 {
		t.Fatal("asked", asked)
	}
	client.Descriptor(t.Context(), "a/../b?c")
	if len(asked) != 1 || asked[0].EscapedPath() != "/trading-review/analytics-jobs/a%2F..%2Fb%3Fc/result" ||
		asked[0].RawQuery != "" {
		t.Fatal("asked", asked)
	}

	for name, change := range map[string]func(*Options){
		"plain HTTP":        func(o *Options) { o.Origin = "http://compute.internal" },
		"path":              func(o *Options) { o.Origin += "/api" },
		"user":              func(o *Options) { o.Origin = "https://u@compute.internal" },
		"no credential":     func(o *Options) { o.Credential = nil },
		"no timeout":        func(o *Options) { o.Timeout = 0 },
		"shorter transfers": func(o *Options) { o.TransferTimeout = time.Millisecond },
	} {
		wrong := right
		change(&wrong)
		if _, err := New(wrong); !errors.Is(err, ErrConfig) {
			t.Error(name, err)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
