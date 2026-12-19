// Package subtreedelete serves authenticated internal Account, Book and ImportSession DELETEs.
package subtreedelete

import (
	"context"
	"crypto/tls"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
)

const bookPrefix = "/internal/trading-review/v1/books/"
const accountPrefix = "/internal/trading-review/v1/accounts/"
const sessionPrefix = "/internal/trading-review/v1/import-sessions/"

type subtree struct {
	prefix, targetType, scope string
	// legacyScope is a stored spelling that a replayed request keeps.
	legacyScope string
}

type admitDelete func(context.Context, owneradmission.Request, func() (deleteInput, error)) (receiptData, error)

type Handler struct {
	target  subtree
	admit   admitDelete
	timeout time.Duration
}

func NewBook(admit owneradmission.DeleteBook, timeout time.Duration) (*Handler, error) {
	if admit == nil || timeout <= 0 {
		return nil, owneradmission.ErrConfig
	}
	target := subtree{prefix: bookPrefix, targetType: "TRADING_BOOK", scope: "BOOK_SUBTREE"}
	return &Handler{target: target, timeout: timeout, admit: func(ctx context.Context, request owneradmission.Request, decode func() (deleteInput, error)) (receiptData, error) {
		receipt, err := admit(ctx, request, func() (bookdelete.Input, error) {
			input, err := decode()
			return bookdelete.Input{BookID: strconv.FormatInt(input.id, 10), Key: input.key}, err
		})
		return receiptData{
			id: receipt.ID, targetID: receipt.BookID, state: receipt.State, affected: affectedResources(receipt.Affected),
			requestedAt: receipt.RequestedAt, revokedAt: receipt.RevokedAt, updatedAt: receipt.UpdatedAt,
			backupPurgeDueAt: receipt.BackupPurgeDueAt, completedAt: receipt.CompletedAt,
			failureCode: receipt.FailureCode, components: receipt.VerifiedComponents,
		}, err
	}}, nil
}

func NewAccount(admit owneradmission.DeleteAccount, timeout time.Duration) (*Handler, error) {
	if admit == nil || timeout <= 0 {
		return nil, owneradmission.ErrConfig
	}
	target := subtree{prefix: accountPrefix, targetType: "TRADING_ACCOUNT", scope: "ACCOUNT_SUBTREE"}
	return &Handler{target: target, timeout: timeout, admit: func(ctx context.Context, request owneradmission.Request, decode func() (deleteInput, error)) (receiptData, error) {
		receipt, err := admit(ctx, request, func() (accountdelete.Input, error) {
			input, err := decode()
			return accountdelete.Input{AccountID: input.id, Key: input.key}, err
		})
		return receiptData{
			id: receipt.ID, targetID: receipt.AccountID, state: receipt.State, affected: affectedResources(receipt.Affected),
			requestedAt: receipt.RequestedAt, revokedAt: receipt.RevokedAt, updatedAt: receipt.UpdatedAt,
			backupPurgeDueAt: receipt.BackupPurgeDueAt, completedAt: receipt.CompletedAt,
			failureCode: receipt.FailureCode, components: receipt.VerifiedComponents,
		}, err
	}}, nil
}

func NewImportSession(admit owneradmission.DeleteImportSession, timeout time.Duration) (*Handler, error) {
	if admit == nil || timeout <= 0 {
		return nil, owneradmission.ErrConfig
	}
	target := subtree{prefix: sessionPrefix, targetType: "TRADING_IMPORT_SESSION", scope: "IMPORT_SESSION_SUBTREE", legacyScope: "IMPORT_SUBTREE"}
	return &Handler{target: target, timeout: timeout, admit: func(ctx context.Context, request owneradmission.Request, decode func() (deleteInput, error)) (receiptData, error) {
		receipt, err := admit(ctx, request, func() (sessiondelete.Input, error) {
			input, err := decode()
			return sessiondelete.Input{SessionID: input.id, Key: input.key}, err
		})
		return receiptData{
			id: receipt.ID, targetID: receipt.SessionID, requestedScope: receipt.RequestedScope,
			state: receipt.State, affected: affectedResources(receipt.Affected),
			requestedAt: receipt.RequestedAt, revokedAt: receipt.RevokedAt, updatedAt: receipt.UpdatedAt,
			backupPurgeDueAt: receipt.BackupPurgeDueAt, completedAt: receipt.CompletedAt,
			failureCode: receipt.FailureCode, components: receipt.VerifiedComponents,
		}, err
	}}, nil
}

func MatchesImportSession(r *http.Request) bool {
	return matches(r, sessionPrefix)
}

func MatchesBook(r *http.Request) bool {
	return matches(r, bookPrefix)
}

func MatchesAccount(r *http.Request) bool {
	return matches(r, accountPrefix)
}

func matches(r *http.Request, prefix string) bool {
	id, matched := strings.CutPrefix(r.URL.Path, prefix)
	return r.Method == http.MethodDelete && matched && id != "" && !strings.Contains(id, "/")
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !matches(r, h.target.prefix) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, h.target.prefix)

	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()
	ctx, err := tracecontext.FromHeaders(ctx, r.Header)
	traceID := tracecontext.ID(ctx)
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}
	if !ownertransport.WithinRequestBudget(r) {
		writeError(w, r, traceID, errInvalidInput)
		return
	}
	if r.TLS == nil || !r.TLS.HandshakeComplete || r.TLS.Version < tls.VersionTLS12 {
		writeError(w, r, traceID, owneradmission.ErrService)
		return
	}
	request, err := ownertransport.ReadCredentials(r.Header)
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}

	decoded := false
	receipt, err := h.admit(ctx, request, func() (deleteInput, error) {
		input, err := readInput(r, id)
		decoded = err == nil
		return input, err
	})
	if ctx.Err() != nil && !outcomeUnknown(err) {
		err = ctx.Err()
	}
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}
	if !decoded {
		writeError(w, r, traceID, errReceiptIntegrity)
		return
	}

	body, err := marshalReceipt(h.target, id, receipt)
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
