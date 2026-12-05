package importsession

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
)

type UploadHandler struct {
	upload  func(context.Context, owneradmission.Request, string, importartifact.ReadUpload) (importartifact.Result, error)
	timeout time.Duration
}

func NewUpload(upload func(context.Context, owneradmission.Request, string, importartifact.ReadUpload) (importartifact.Result, error), timeout time.Duration) *UploadHandler {
	return &UploadHandler{upload: upload, timeout: timeout}
}

func uploadSessionSegment(r *http.Request) (string, bool) {
	tail, prefix := strings.CutPrefix(r.URL.EscapedPath(), sessionPrefix)
	session, suffix := strings.CutSuffix(tail, "/artifacts")
	return session, r.Method == http.MethodPost && prefix && suffix && session != "" && !strings.Contains(session, "/")
}

func MatchesUpload(r *http.Request) bool {
	_, matched := uploadSessionSegment(r)
	return matched
}

func (h *UploadHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	session, matched := uploadSessionSegment(r)
	if !matched {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()
	ctx, err := tracecontext.FromHeaders(ctx, r.Header)
	traceID := tracecontext.ID(ctx)
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}
	if !ownertransport.WithinRequestBudget(r) {
		writeError(w, r, traceID, importartifact.ErrInvalidArgument)
		return
	}
	if r.TLS == nil || !r.TLS.HandshakeComplete || r.TLS.Version < tls.VersionTLS12 {
		writeError(w, r, traceID, owneradmission.ErrService)
		return
	}
	if !canonicalID(session) || r.URL.EscapedPath() != r.URL.Path ||
		r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" {
		writeError(w, r, traceID, importartifact.ErrInvalidArgument)
		return
	}
	key, ok := ownertransport.SingleHeader(r.Header, "Idempotency-Key", 128)
	if !ok || !idempotency.ValidKey(key) {
		writeError(w, r, traceID, importartifact.ErrInvalidKey)
		return
	}
	credentials, err := ownertransport.ReadCredentials(r.Header)
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}

	var raw []byte
	read := func(ctx context.Context) (importartifact.UploadInput, io.Reader, error) {
		input, file, err := readUploadMultipart(ctx, w, r)
		raw = file
		input.Key = key
		return input, bytes.NewReader(raw), err
	}
	result, err := h.upload(ctx, credentials, session, read)
	clear(raw)
	raw = nil
	if ctx.Err() != nil && !errors.Is(err, importartifact.ErrOutcomeUnknown) && !errors.Is(err, importartifact.ErrBodyDeadline) {
		err = ctx.Err()
	}
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}

	dto, err := projectArtifact(result.Artifact, session)
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}
	body, err := json.Marshal(dto)
	if err != nil {
		writeError(w, r, traceID, importartifact.ErrIntegrity)
		return
	}
	status := http.StatusOK
	if result.Created {
		status = http.StatusCreated
	}
	w.WriteHeader(status)
	w.Write(body)
}
