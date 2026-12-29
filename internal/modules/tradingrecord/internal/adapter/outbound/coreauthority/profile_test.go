package coreauthority

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

func TestTLSAuthorityBindsTheValidatedOperationProfile(t *testing.T) {
	profiles := []authority.Profile{
		authority.MetadataProfile, authority.AccountListProfile, authority.BookListProfile,
		authority.AccountCreateProfile, authority.BookCreateProfile, authority.BookDeleteProfile, authority.AccountDeleteProfile, authority.ImportCreateProfile,
		authority.ImportSessionGetProfile, authority.ImportSessionListProfile, authority.ImportArtifactUploadProfile,
		authority.ImportArtifactDeleteProfile, authority.ImportValidateProfile, authority.ImportRetryProfile,
		authority.AnalysisAdmitProfile, authority.AnalysisRunGetProfile, authority.AnalysisRunListProfile,
		authority.AnalysisReviewGetProfile, authority.AnalysisMetricGetProfile,
		authority.AnalysisUnitListProfile, authority.AnalysisUnitGetProfile,
		authority.LedgerRevisionGetProfile, authority.LedgerRevisionListProfile,
	}
	for _, profile := range profiles {
		t.Run(profile.Scope(), func(t *testing.T) {
			e := expected()
			e.Profile = profile
			var scope atomic.Value
			scope.Store(profile.Scope())
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request map[string]string
				if json.NewDecoder(r.Body).Decode(&request) != nil || len(request) != 3 || request["delegation"] != e.Token {
					t.Error("profile changed authority request body")
				}
				body := reply(e, request["checkId"])
				body["scope"] = scope.Load().(string)
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Cache-Control", "no-store")
				json.NewEncoder(w).Encode(body)
			}))
			defer server.Close()
			client, err := New(optionsFor(server))
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()

			if _, err := client.Check(context.Background(), e); err != nil {
				t.Fatal("supported profile rejected", err)
			}
			for _, other := range profiles {
				if other == profile {
					continue
				}
				scope.Store(other.Scope())
				result, err := client.Check(context.Background(), e)
				if !errors.Is(err, owneradmission.ErrAuthorityUnavailable) || result.MemberID != "" {
					t.Fatal("schema-valid reply for another operation accepted")
				}
			}
		})
	}
}

func TestAuthorityUnknownProfileHasNoMetadataFallback(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1); w.WriteHeader(500) }))
	defer server.Close()
	client, err := New(optionsFor(server))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for _, profile := range []authority.Profile{0, 255} {
		e := expected()
		e.Profile = profile
		if _, err := client.Check(context.Background(), e); !errors.Is(err, owneradmission.ErrAuthorityUnavailable) {
			t.Fatal("invalid profile accepted")
		}
	}
	if requests.Load() != 0 {
		t.Fatal("invalid profile reached remote authority")
	}
}
