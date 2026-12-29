package importsession

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
)

const validationSuffix = "/validation"

// maxValidateBodyBytes bounds a request that can carry one full version set (the stored pin is at most 32 KiB).
const maxValidateBodyBytes = 64 << 10

type validateHandler struct {
	validate func(context.Context, owneradmission.Request, func() (importvalidate.Command, error)) (query.SessionView, error)
	timeout  time.Duration
}

func newValidate(
	validate func(context.Context, owneradmission.Request, func() (importvalidate.Command, error)) (query.SessionView, error),
	timeout time.Duration,
) *validateHandler {
	return &validateHandler{validate: validate, timeout: timeout}
}

// matchesValidate identifies the validation POST before the handler validates the Session ID.
func matchesValidate(r *http.Request) bool {
	_, matches := actionSegment(r, validationSuffix)
	return r.Method == http.MethodPost && matches
}

func (h *validateHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	id, matches := actionSegment(r, validationSuffix)
	if r.Method != http.MethodPost || !matches {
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
		writeError(w, r, traceID, importvalidate.ErrInvalidArgument)
		return
	}
	if r.TLS == nil || !r.TLS.HandshakeComplete || r.TLS.Version < tls.VersionTLS12 {
		writeError(w, r, traceID, owneradmission.ErrService)
		return
	}
	credentials, err := ownertransport.ReadCredentials(r.Header)
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}

	decoded := false
	view, err := h.validate(ctx, credentials, func() (importvalidate.Command, error) {
		input, err := readValidateCommand(ctx, w, r, id)
		decoded = err == nil
		return input, err
	})
	if ctx.Err() != nil && !errors.Is(err, importvalidate.ErrOutcomeUnknown) {
		err = ctx.Err()
	}
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}
	if !decoded || view.ID != id {
		writeError(w, r, traceID, importvalidate.ErrIntegrity)
		return
	}

	body, err := marshalSession(view)
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}
	if err := ctx.Err(); err != nil {
		writeError(w, r, traceID, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
	w.Write(body)
}

// actionSegment returns the ID segment of a Session action path such as /validation.
func actionSegment(r *http.Request, action string) (string, bool) {
	tail, prefix := strings.CutPrefix(r.URL.EscapedPath(), sessionPrefix)
	id, suffix := strings.CutSuffix(tail, action)
	return id, prefix && suffix && id != "" && !strings.Contains(id, "/")
}

func readValidateCommand(ctx context.Context, w http.ResponseWriter, r *http.Request, id string) (importvalidate.Command, error) {
	if !canonicalID(id) || r.URL.EscapedPath() != r.URL.Path ||
		r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" {
		return importvalidate.Command{}, importvalidate.ErrInvalidArgument
	}

	key, ok := ownertransport.SingleHeader(r.Header, "Idempotency-Key", 128)
	if !ok || !idempotency.ValidKey(key) {
		return importvalidate.Command{}, errKeyInvalid
	}

	fields, err := ownertransport.ReadBoundedWriteObject(ctx, w, r, maxValidateBodyBytes, "targetVersionSet")
	if errors.Is(err, ownertransport.ErrInvalidWriteBody) {
		return importvalidate.Command{}, importvalidate.ErrInvalidArgument
	}
	if err != nil {
		return importvalidate.Command{}, err
	}

	// An omitted field and an explicit null both mean the Session's own pin. A value that is not an object
	// cannot be a version set, so it is a malformed request rather than a version mismatch.
	target := ""
	if raw := bytes.TrimSpace(fields["targetVersionSet"]); len(raw) != 0 && !bytes.Equal(raw, []byte("null")) {
		if raw[0] != '{' {
			return importvalidate.Command{}, importvalidate.ErrInvalidArgument
		}
		target = string(raw)
	}

	session, _ := parseSessionID(id)
	return importvalidate.Command{SessionID: session, Key: key, Target: target}, nil
}
