// Package inputgrant serves the single-read download Compute performs with a grant token.
package inputgrant

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
)

type handler struct {
	redeem  inputgrant.Redeem
	timeout time.Duration
}

// New returns a handler for inputgrant.RedemptionPath. The token in the path is the only credential, so
// nothing here logs the path. timeout bounds both the preparation and the response write.
func New(redeem inputgrant.Redeem, timeout time.Duration) http.Handler {
	return &handler{redeem: redeem, timeout: timeout}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token, ok := pathToken(r)
	if !ok {
		refuse(w, http.StatusNotFound, "RESOURCE_NOT_FOUND")
		return
	}

	// A slow reader must not hold a download slot forever. Not every ResponseWriter supports deadlines.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(h.timeout))
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()

	download, err := h.redeem(ctx, token)
	if errors.Is(err, inputgrant.ErrNotFound) {
		refuse(w, http.StatusNotFound, "RESOURCE_NOT_FOUND")
		return
	}
	if err != nil {
		refuse(w, http.StatusServiceUnavailable, "TEMPORARY_DEPENDENCY_FAILURE")
		return
	}
	defer download.Body.Close()

	// Compute accepts the exact media type and an identity encoding only, so no Content-Encoding is set.
	header := w.Header()
	header.Set("Cache-Control", "no-store")
	header.Set("Content-Type", download.MediaType)
	header.Set("Content-Length", strconv.FormatInt(download.ByteSize, 10))
	header.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	// A broken stream leaves the grant consumed; Compute asks for a new attempt.
	_, _ = io.Copy(w, download.Body)
}

func pathToken(r *http.Request) (string, bool) {
	if r.Method != http.MethodGet || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.RawPath != "" ||
		r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		return "", false
	}
	token, ok := strings.CutPrefix(r.URL.Path, inputgrant.RedemptionPath)

	return token, ok && token != "" && !strings.Contains(token, "/")
}

func refuse(w http.ResponseWriter, status int, code string) {
	header := w.Header()
	header.Set("Cache-Control", "no-store")
	header.Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `{"code":"`+code+`"}`)
}
