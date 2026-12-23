package analysisrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/httpinput"
)

// maxBodyBytes bounds the request: one analysisConfig and at most one analyticsVersionSet.
const maxBodyBytes = 16 << 10

// admit reads the body only after the operation and the current authority are admitted.
func (h *Handler) admit(
	ctx context.Context, w http.ResponseWriter, r *http.Request, request owneradmission.Request, revisionID string,
) {
	var run contract.Run
	var outcome error
	admitted := false
	err := h.options.Access.Admit(ctx, request, func(ctx context.Context, member owneradmission.Member) error {
		command, err := readCommand(ctx, w, r, revisionID)
		if err != nil {
			return err
		}
		if command.OwnerID, err = strconv.ParseInt(member.ID, 10, 64); err != nil {
			return owneradmission.ErrAuthorityUnavailable
		}
		command.MemberRevision = member.Revision

		run, outcome = h.options.Admit(ctx, command)
		admitted = outcome == nil
		return outcome
	})
	// A commit that may have happened is reported as such even after the request budget ended.
	if errors.Is(outcome, contract.ErrOutcomeUnknown) {
		err = outcome
	} else if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		writeError(w, r, traceID(ctx), err)
		return
	}
	if !admitted || run.RevisionID != revisionID {
		writeError(w, r, traceID(ctx), contract.ErrIntegrity)
		return
	}

	writeRun(ctx, w, r, http.StatusAccepted, run)
}

// readCommand checks the shape the public schema gives the request. The values are the use case's.
func readCommand(ctx context.Context, w http.ResponseWriter, r *http.Request, revisionID string) (contract.Command, error) {
	if r.URL.EscapedPath() != r.URL.Path || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" {
		return contract.Command{}, contract.ErrInvalidArgument
	}
	key, ok := httpinput.SingleHeader(r.Header, "Idempotency-Key", 128)
	if !ok || !idempotency.ValidKey(key) {
		return contract.Command{}, contract.ErrInvalidKey
	}

	fields, err := httpinput.JSONObject(ctx, w, r, maxBodyBytes,
		"analyticsVersionSet", "analysisConfig", "publishAsLatest")
	switch {
	case errors.Is(err, httpinput.ErrInvalidBody):
		return contract.Command{}, contract.ErrInvalidArgument
	case errors.Is(err, httpinput.ErrDeadlineUnsupported):
		return contract.Command{}, contract.ErrUnavailable
	case err != nil:
		return contract.Command{}, err
	}

	command := contract.Command{RevisionID: revisionID, Key: key, AnalysisConfig: fields["analysisConfig"]}
	if !isObject(command.AnalysisConfig) {
		return contract.Command{}, contract.ErrInvalidArgument
	}
	// analyticsVersionSet is nullable: null is the same as leaving it out.
	if raw, present := fields["analyticsVersionSet"]; present && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		if !isObject(raw) {
			return contract.Command{}, contract.ErrInvalidArgument
		}
		command.VersionSet = raw
	}
	if raw, present := fields["publishAsLatest"]; present {
		var publish *bool
		if json.Unmarshal(raw, &publish) != nil || publish == nil {
			return contract.Command{}, contract.ErrInvalidArgument
		}
		command.PublishAsLatest = publish
	}

	return command, nil
}

func isObject(raw []byte) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 0 && raw[0] == '{'
}
