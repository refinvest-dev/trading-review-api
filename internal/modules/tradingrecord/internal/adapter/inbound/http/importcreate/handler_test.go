package importcreate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

const validImportBody = `{"sourceTimezone":"UTC","reviewTimezone":"Asia/Seoul","declaredPositionMode":"ONE_WAY"}`
const internalPath = "/internal/trading-review/v1/books/9223372036854775807/imports"

func validProjection() importsession.SessionView {
	return importsession.SessionView{
		ID: "9007199254740993", TradingBookID: "9223372036854775807", Status: "RECEIVED",
		SourceTimezone: "UTC", ReviewTimezone: "Asia/Seoul", DeclaredPositionMode: "ONE_WAY",
		DataPolicyVersion: "POLICY", RetentionPolicy: "RETENTION", MaskingPolicyVersion: "MASKING",
		EvidenceRetention: "BOOK_LIFECYCLE", DeletionPolicyVersion: "DELETION", CreatedAt: time.Now(),
		Versions: json.RawMessage(`{"versionSetHash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`),
	}
}

func TestImportPOSTStrictFieldsUnicodeAndByteLimit(t *testing.T) {
	for _, tc := range []struct {
		name, path, body string
		status           int
		code             string
	}{
		{"optional fields omitted", internalPath, validImportBody, 201, ""},
		{"optional nulls", internalPath, strings.TrimSuffix(validImportBody, "}") + `,"dataPolicyVersion":null,"clientRequestReference":null}`, 201, ""},
		{"maximum bytes", internalPath, validImportBody + strings.Repeat(" ", maxBodyBytes-len(validImportBody)), 201, ""},
		{"maximum plus one", internalPath, validImportBody + strings.Repeat(" ", maxBodyBytes+1-len(validImportBody)), 400, "REQUEST_INVALID"},
		{"duplicate key", internalPath, strings.TrimSuffix(validImportBody, "}") + `,"sourceTimezone":"UTC"}`, 400, "REQUEST_INVALID"},
		{"unknown field", internalPath, strings.TrimSuffix(validImportBody, "}") + `,"ownerId":"1"}`, 400, "REQUEST_INVALID"},
		{"missing declared mode", internalPath, `{"sourceTimezone":"UTC","reviewTimezone":"UTC"}`, 400, "REQUEST_INVALID"},
		{"unsupported mode", internalPath, strings.Replace(validImportBody, "ONE_WAY", "HEDGE", 1), 422, "POSITION_MODE_UNSUPPORTED"},
		{"100 supplementary", internalPath, strings.TrimSuffix(validImportBody, "}") + `,"clientRequestReference":"` + strings.Repeat("😀", 100) + `"}`, 201, ""},
		{"101 supplementary", internalPath, strings.TrimSuffix(validImportBody, "}") + `,"clientRequestReference":"` + strings.Repeat("😀", 101) + `"}`, 400, "REQUEST_INVALID"},
		{"unpaired surrogate", internalPath, strings.TrimSuffix(validImportBody, "}") + `,"clientRequestReference":"\ud800"}`, 400, "REQUEST_INVALID"},
		{"escaped Book ID", strings.Replace(internalPath, "922", "%3922", 1), validImportBody, 400, "REQUEST_INVALID"},
		{"noncanonical Book ID", strings.Replace(internalPath, "922", "0922", 1), validImportBody, 400, "REQUEST_INVALID"},
		{"empty query", internalPath + "?", validImportBody, 400, "REQUEST_INVALID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := New(func(_ context.Context, _ owneradmission.Request, decode func() (command.Command, error)) (importsession.SessionView, error) {
				data, err := decode()
				if err == nil && (data.BookID != "9223372036854775807" || data.OwnerID != "" || data.Key != "test-key") {
					t.Fatalf("unexpected command identity %+v", data)
				}
				return validProjection(), err
			}, time.Second)
			r := httptest.NewRequest(http.MethodPost, "https://go.invalid"+tc.path, strings.NewReader(tc.body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer example")
			r.Header.Set("X-RefInvest-User-Delegation", "fixture")
			r.Header.Set("Idempotency-Key", "test-key")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" || (tc.code != "" && !strings.Contains(w.Body.String(), tc.code)) {
				t.Fatal("unexpected HTTP result", w.Code, w.Body.String())
			}
		})
	}
}
