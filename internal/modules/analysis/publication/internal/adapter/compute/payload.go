package compute

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"mime"
	"net/http"
	"strings"

	analysis "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	result "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/port"
)

const payloadsPath = "/trading-review/terminal-payloads/"

// Payload downloads once. The body is taken as it is and never decompressed.
func (c *Client) Payload(ctx context.Context, download port.Download, sink io.Writer) port.Transfer {
	ctx, cancel := context.WithTimeout(ctx, c.transferTimeout)
	defer cancel()

	response, ok := c.get(ctx, payloadsPath, download.PayloadID, "", analysis.ResultMediaType)
	if !ok {
		return port.Transfer{Outcome: port.Unavailable}
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		outcome, _ := refusal(response)
		return port.Transfer{Outcome: outcome}
	}

	if !identity(response) {
		return port.Transfer{Outcome: port.Rejected, Code: result.CodeEncoding}
	}
	mediaType, parameters, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	charset := parameters["charset"]
	if err != nil || mediaType != analysis.ResultMediaType || charset != "" && !strings.EqualFold(charset, "utf-8") {
		return port.Transfer{Outcome: port.Rejected, Code: result.CodeSchema}
	}

	return transfer(response.Body, download, sink)
}

// transfer counts and hashes the bytes that arrive, whatever length was announced, and stops at the first one
// too many.
func transfer(body io.Reader, download port.Download, sink io.Writer) port.Transfer {
	digest := sha256.New()
	limit := min(download.Size, download.Maximum)
	written, err := io.Copy(io.MultiWriter(sink, digest), io.LimitReader(body, limit+1))
	switch {
	case written > download.Maximum:
		return port.Transfer{Outcome: port.Rejected, Code: result.CodePayloadLimit}
	case written > limit:
		return port.Transfer{Outcome: port.Mismatched, Code: result.CodePayloadLength}
	case err != nil:
		// An interrupted body and a full disk both say nothing about the payload.
		return port.Transfer{Outcome: port.Unavailable}
	case written != download.Size:
		return port.Transfer{Outcome: port.Mismatched, Code: result.CodePayloadLength}
	case hex.EncodeToString(digest.Sum(nil)) != download.SHA256:
		return port.Transfer{Outcome: port.Mismatched, Code: result.CodePayloadHash}
	}

	return port.Transfer{Outcome: port.Received}
}
