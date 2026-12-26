package composition

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/coreauthority"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

// deletionRoutes lists each deletion with the caller permission that opens it.
var deletionRoutes = []struct {
	name, path string
	profile    authority.Profile
	enable     func(*OwnerAdmissionOptions)
	allow      func(*OwnerAdmissionCaller)
}{
	{"book", "/internal/trading-review/v1/books/1", authority.BookDeleteProfile,
		func(o *OwnerAdmissionOptions) {
			o.DeleteBook = func(context.Context, bookdelete.Command, int64) (bookdelete.Receipt, error) {
				panic("unauthorized book deletion")
			}
		}, func(c *OwnerAdmissionCaller) { c.DeleteBookAllowed = true }},
	{"account", "/internal/trading-review/v1/accounts/1", authority.AccountDeleteProfile,
		func(o *OwnerAdmissionOptions) {
			o.DeleteAccount = func(context.Context, accountdelete.Command, int64) (accountdelete.Receipt, error) {
				panic("unauthorized account deletion")
			}
		}, func(c *OwnerAdmissionCaller) { c.DeleteAccountAllowed = true }},
	{"artifact", "/internal/trading-review/v1/source-artifacts/1", authority.ImportArtifactDeleteProfile,
		func(o *OwnerAdmissionOptions) {
			o.DeleteArtifact = func(context.Context, artifactdelete.Command, int64) (artifactdelete.Receipt, error) {
				panic("unauthorized artifact deletion")
			}
		}, func(c *OwnerAdmissionCaller) { c.DeleteArtifactAllowed = true }},
	{"import session", sessionPath, authority.ImportSessionDeleteProfile,
		func(o *OwnerAdmissionOptions) {
			o.DeleteImportSession = func(context.Context, sessiondelete.Command, int64) (sessiondelete.Receipt, error) {
				panic("unauthorized session deletion")
			}
		}, func(c *OwnerAdmissionCaller) { c.DeleteImportSessionAllowed = true }},
}

// delegatedRequest carries the audience and the scope of the operation, which differ between the deletions.
func delegatedRequest(t *testing.T, key *rsa.PrivateKey, method, path string, profile authority.Profile) *http.Request {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": routingIssuer, "aud": profile.Audience(), "sub": "1", "act": map[string]string{"sub": "core-api"},
		"scope": profile.Scope(), "iat": routingNow, "nbf": routingNow, "exp": routingNow + 60, "jti": "routing",
	})
	token.Header["typ"], token.Header["kid"] = "refinvest-user-delegation+jwt", "k1"
	compact, err := token.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}

	r := routingRequest(t, key, method, path, profile.Scope())
	r.Header.Set("X-RefInvest-User-Delegation", compact)
	return r
}

func TestDeletionRoutingSelectsEachEnabledOperation(t *testing.T) {
	key := routingKey(t)
	all := routingOptions(t, key)
	// The creation takes what no operation matches, so a deletion is reached only by its own route.
	all.CreateAccount = func(context.Context, accountcreate.Command, int64) (accountcreate.Result, error) {
		panic("unauthorized account creation")
	}
	for _, route := range deletionRoutes {
		route.enable(&all)
	}
	for _, route := range importRoutes {
		route.enable(&all)
	}
	combined := openRouting(t, all)

	for _, enabled := range deletionRoutes {
		t.Run(enabled.name, func(t *testing.T) {
			requireRouted(t, combined, delegatedRequest(t, key, http.MethodDelete, enabled.path, enabled.profile))

			options := routingOptions(t, key)
			enabled.enable(&options)
			alone := openRouting(t, options)
			for _, route := range deletionRoutes {
				r := delegatedRequest(t, key, http.MethodDelete, route.path, route.profile)
				if route.name == enabled.name {
					requireRouted(t, alone, r)
				} else {
					requireUnmatched(t, alone, r)
				}
			}
		})
	}
}

// The credential of the authority is the first thing that an allowed request asks for with its deadline.
func TestDeletionGivesTheAuthorityTheRequestTimeout(t *testing.T) {
	key := routingKey(t)
	for _, route := range deletionRoutes {
		t.Run(route.name, func(t *testing.T) {
			options := routingOptions(t, key)
			route.enable(&options)
			route.allow(&options.Callers[0])
			options.AuthorityTimeout = options.RequestTimeout
			var left time.Duration
			options.AuthorityCredential = func(ctx context.Context) (string, error) {
				if deadline, bounded := ctx.Deadline(); bounded {
					left = time.Until(deadline)
				}
				return "", errors.New("no credential")
			}

			requireErrorCode(t, openRouting(t, options), delegatedRequest(t, key, http.MethodDelete, route.path, route.profile),
				http.StatusServiceUnavailable, "AUTHORITY_UNAVAILABLE")
			if left < options.RequestTimeout/2 || left > options.RequestTimeout {
				t.Fatalf("%s left of %s", left, options.RequestTimeout)
			}
		})
	}
}

func TestOwnerHTTPClosesTheAdmissionOfAnalysisRoutesThatFail(t *testing.T) {
	key := routingKey(t)
	options := routingOptions(t, key)
	failed := errors.New("analysis routes failed")
	var access owneradmission.AnalysisAccess
	options.MountAnalysis = func(given owneradmission.AnalysisAccess) (AnalysisRoutes, error) {
		access = given
		return nil, failed
	}

	if handler, close, err := NewOwnerHTTP(options); handler != nil || close != nil || err != failed {
		t.Fatalf("handler=%v err=%v", handler, err)
	}
	r := delegatedRequest(t, key, http.MethodGet, "/", authority.AnalysisRunGetProfile)
	err := access.GetRun(t.Context(), owneradmission.Request{
		ServiceCredential: routingCredential, Delegation: r.Header.Get("X-RefInvest-User-Delegation"),
	}, nil)
	if !errors.Is(err, owneradmission.ErrUnavailable) {
		t.Fatal("the admission is still open", err)
	}
}

// Analysis admits its operations without a route here, as NewAnalysisAccess needs.
func TestOwnerHTTPRequiresARoute(t *testing.T) {
	options := routingOptions(t, routingKey(t))
	options.Analysis = true
	if handler, close, err := NewOwnerHTTP(options); handler != nil || close != nil || !errors.Is(err, owneradmission.ErrConfig) {
		t.Fatalf("handler=%v err=%v", handler, err)
	}
}

// useAuthority approves every delegation over TLS and reports each connection that ends.
func useAuthority(t *testing.T, options *OwnerAdmissionOptions) (closed <-chan struct{}) {
	t.Helper()
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct{ Delegation, CheckID string }
		reply := map[string]any{}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
			return
		}
		var claims map[string]json.RawMessage
		payload, err := base64.RawURLEncoding.DecodeString(strings.Split(input.Delegation, ".")[1])
		if err != nil || json.Unmarshal(payload, &claims) != nil {
			t.Error("invalid delegation")
			return
		}
		for _, name := range []string{"sub", "iss", "aud", "scope", "jti", "exp"} {
			reply[name] = claims[name]
		}
		digest := sha256.Sum256([]byte(input.Delegation))
		reply["active"], reply["checkId"], reply["actor"] = true, input.CheckID, "core-api"
		reply["tokenSha256"], reply["policyRevision"] = hex.EncodeToString(digest[:]), "1"
		reply["checkedAt"] = time.Unix(routingNow, 0).UTC().Format(time.RFC3339Nano)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(reply)
	}))
	ended := make(chan struct{}, 8)
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			ended <- struct{}{}
		}
	}
	server.StartTLS()
	t.Cleanup(server.Close)

	options.AuthorityRootCAs = x509.NewCertPool()
	options.AuthorityRootCAs.AddCert(server.Certificate())
	options.AuthorityEndpoint = server.URL + coreauthority.Path
	options.AuthorityCredential = func(context.Context) (string, error) { return strings.Repeat("B", 43), nil }
	return ended
}

// emptyImportList serves a page without sessions to the caller.
func emptyImportList(options *OwnerAdmissionOptions, responseBytes int) {
	options.Callers[0].ListImportSessionsAllowed = true
	options.ImportSessionListResponseBytes = responseBytes
	options.ListImportSessions = func(_ context.Context, q importsession.ListQuery) (importsession.Page, error) {
		return importsession.Page{Items: []importsession.SessionView{}, Page: q.Page, Size: q.Size}, nil
	}
}

func TestImportListKeepsItsResponseBudget(t *testing.T) {
	key := routingKey(t)
	list := func(t *testing.T, responseBytes int) *httptest.ResponseRecorder {
		options := routingOptions(t, key)
		useAuthority(t, &options)
		emptyImportList(&options, responseBytes)
		w := httptest.NewRecorder()
		openRouting(t, options).ServeHTTP(w, delegatedRequest(t, key, http.MethodGet, bookImportsPath, authority.ImportSessionListProfile))
		return w
	}

	whole := list(t, 4096)
	if whole.Code != http.StatusOK || whole.Body.Len() == 0 {
		t.Fatalf("status=%d body=%q", whole.Code, whole.Body)
	}
	if exact := list(t, whole.Body.Len()); exact.Code != http.StatusOK {
		t.Fatalf("a page of the whole budget: status=%d body=%q", exact.Code, exact.Body)
	}
	if over := list(t, whole.Body.Len()-1); over.Code != http.StatusServiceUnavailable {
		t.Fatalf("a page over the budget: status=%d body=%q", over.Code, over.Body)
	}
}

// heldWriter stops at the first byte of the body until release is closed.
type heldWriter struct {
	*httptest.ResponseRecorder
	once             sync.Once
	writing, release chan struct{}
}

func (w *heldWriter) Write(body []byte) (int, error) {
	w.once.Do(func() { close(w.writing) })
	<-w.release
	return w.ResponseRecorder.Write(body)
}

// The admission gate is free again while a page is written, so only the limit of the list refuses the second one.
func TestImportListHoldsItsSlotUntilThePageIsWritten(t *testing.T) {
	key := routingKey(t)
	options := routingOptions(t, key)
	useAuthority(t, &options)
	emptyImportList(&options, 4096)
	handler := openRouting(t, options)
	list := func() *http.Request {
		return delegatedRequest(t, key, http.MethodGet, bookImportsPath, authority.ImportSessionListProfile)
	}

	first := &heldWriter{ResponseRecorder: httptest.NewRecorder(), writing: make(chan struct{}), release: make(chan struct{})}
	request, done := list(), make(chan struct{})
	go func() {
		defer close(done)
		handler.ServeHTTP(first, request)
	}()
	release := sync.OnceFunc(func() { close(first.release) })
	defer func() { release(); <-done }()
	select {
	case <-first.writing:
	case <-done:
		t.Fatalf("no page was written: status=%d", first.Code)
	}

	requireErrorCode(t, handler, list(), http.StatusServiceUnavailable, "TRADING_REVIEW_UNAVAILABLE")
	release()
	<-done
	if first.Code != http.StatusOK {
		t.Fatalf("status=%d body=%q", first.Code, first.Body)
	}
	after := httptest.NewRecorder()
	if handler.ServeHTTP(after, list()); after.Code != http.StatusOK {
		t.Fatalf("the slot was not released: status=%d body=%q", after.Code, after.Body)
	}
}

func TestOwnerHTTPCloseEndsTheAuthorityConnection(t *testing.T) {
	key := routingKey(t)
	options := routingOptions(t, key)
	closed := useAuthority(t, &options)
	emptyImportList(&options, 4096)
	handler, close, err := NewOwnerHTTP(options)
	if err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, delegatedRequest(t, key, http.MethodGet, bookImportsPath, authority.ImportSessionListProfile))
	if w.Code != http.StatusOK || len(closed) != 0 {
		close()
		t.Fatalf("status=%d, %d connections ended before close", w.Code, len(closed))
	}
	close()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the connection to the authority is still open")
	}
}
