package artifactgrant

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
)

func serve(request *http.Request, redeem artifactgrant.Redeem) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	New(redeem, time.Second).ServeHTTP(recorder, request)
	return recorder
}

func TestHandlerStreamsTheArtifactWithoutCaching(t *testing.T) {
	var seen string
	response := serve(httptest.NewRequest(http.MethodGet, artifactgrant.RedemptionPath+"abc.def", nil),
		func(_ context.Context, token string) (artifactgrant.Download, error) {
			seen = token
			return artifactgrant.Download{Body: io.NopCloser(strings.NewReader("a,b\n")), ByteSize: 4, ContentType: "text/csv"}, nil
		})
	if response.Code != http.StatusOK || response.Body.String() != "a,b\n" || seen != "abc.def" {
		t.Fatal(response.Code, response.Body.String())
	}
	header := response.Header()
	if header.Get("Cache-Control") != "no-store" || header.Get("Content-Type") != "text/csv" ||
		header.Get("Content-Length") != "4" || header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal(header)
	}
}

func TestHandlerAnswersEveryRefusalAlikeAndHidesCauses(t *testing.T) {
	calls := 0
	refused := func(context.Context, string) (artifactgrant.Download, error) {
		calls++
		return artifactgrant.Download{}, artifactgrant.ErrNotFound
	}
	base := artifactgrant.RedemptionPath
	for name, request := range map[string]*http.Request{
		"post":          httptest.NewRequest(http.MethodPost, base+"t", nil),
		"head":          httptest.NewRequest(http.MethodHead, base+"t", nil),
		"query":         httptest.NewRequest(http.MethodGet, base+"t?a=1", nil),
		"body":          httptest.NewRequest(http.MethodGet, base+"t", strings.NewReader("x")),
		"extra segment": httptest.NewRequest(http.MethodGet, base+"t/u", nil),
		"escaped":       httptest.NewRequest(http.MethodGet, base+"t%2Fu", nil),
		"no token":      httptest.NewRequest(http.MethodGet, base, nil),
		"other path":    httptest.NewRequest(http.MethodGet, "/internal/trading-review/artifacts/t", nil),
	} {
		response := serve(request, refused)
		if response.Code != http.StatusNotFound || response.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d", name, response.Code)
		}
	}
	if calls != 0 {
		t.Fatal("a malformed request reached the use case")
	}

	response := serve(httptest.NewRequest(http.MethodGet, base+"secret-token", nil), refused)
	if response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), "secret-token") {
		t.Fatal(response.Code, response.Body.String())
	}
	response = serve(httptest.NewRequest(http.MethodGet, base+"secret-token", nil),
		func(context.Context, string) (artifactgrant.Download, error) {
			return artifactgrant.Download{}, artifactgrant.ErrUnavailable
		})
	if response.Code != http.StatusServiceUnavailable || response.Body.String() != `{"code":"TEMPORARY_DEPENDENCY_FAILURE"}` {
		t.Fatal(response.Code, response.Body.String())
	}
}
