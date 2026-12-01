package importcreate_test

import (
	"errors"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
)

func (h *harness) getSession(t *testing.T) importsession.Get {
	t.Helper()
	module, err := tradingrecord.New(h.pool)
	if err != nil {
		t.Fatal(err)
	}

	get, err := module.NewImportSessionQuery(h.runner, func() time.Time { return instant })
	if err != nil {
		t.Fatal(err)
	}
	return get
}

func TestImportSessionQueryVisibilityAndLifecycle(t *testing.T) {
	h := admissionSetup(t)
	created, err := h.admission(t, nil)(h.ctx, request(), 1)
	if err != nil {
		t.Fatal(err)
	}
	input := importsession.Query{OwnerID: request().OwnerID, SessionID: created.ID}
	foreign := importsession.Query{OwnerID: "9007199254740994", SessionID: created.ID}
	get := h.getSession(t)

	requireError := func(input importsession.Query, expected error) {
		t.Helper()
		view, err := get(h.ctx, input)
		if !errors.Is(err, expected) || view.ID != "" {
			t.Fatalf("GET error = %v, want %v with no projection", err, expected)
		}
	}
	apply := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.other.Exec(h.ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	for _, invalid := range []string{"", "0", "03", "+7", "-1", "9223372036854775808"} {
		requireError(importsession.Query{OwnerID: input.OwnerID, SessionID: invalid}, importsession.ErrInvalidArgument)
	}
	requireError(importsession.Query{OwnerID: "01", SessionID: input.SessionID}, importsession.ErrInvalidArgument)
	requireError(importsession.Query{OwnerID: input.OwnerID, SessionID: "12"}, importsession.ErrNotFound)
	requireError(foreign, importsession.ErrNotFound)

	view, err := get(h.ctx, input)
	if err != nil || view.ID != created.ID || view.TradingBookID != created.TradingBookID || view.Status != "RECEIVED" {
		t.Fatal("GET did not return the newly created Session", err)
	}

	apply(`UPDATE trading_import_sessions SET status='VALIDATING',validation_started_at=created_at`)
	view, err = get(h.ctx, input)
	if err != nil || view.Status != "VALIDATING" || view.ValidationStartedAt == nil {
		t.Fatal("GET did not return current progress", err)
	}

	for _, status := range []string{"REJECTED", "PROCESSING_FAILED"} {
		apply(`UPDATE trading_import_sessions SET status=$1,failure_code='TEST_FAILURE',
failure_retryable=false,failure_user_action='WAIT_FOR_RECOVERY',failure_occurred_at=created_at`, status)
		view, err := get(h.ctx, input)
		if err != nil || view.Status != status || view.Failure == nil || view.CompletedAt == nil ||
			view.CreatedLedgerRevisionID != nil || view.QualitySummary != nil {
			t.Fatalf("GET returned an inconsistent %s projection: %v", status, err)
		}
	}

	apply(`UPDATE trading_books SET status='ARCHIVED' WHERE id=$1`, bookID)
	requireError(input, importsession.ErrDeleted)
	requireError(foreign, importsession.ErrNotFound)

	apply(`UPDATE trading_books SET status='ACTIVE' WHERE id=$1`, bookID)
	apply(`UPDATE trading_import_sessions SET deletion_pending=true`)
	requireError(input, importsession.ErrDeleted)
	requireError(foreign, importsession.ErrNotFound)

	if count(t, h, "trading_idempotency") != 1 || count(t, h, "trading_import_sessions") != 1 || h.selected.Load() != 1 {
		t.Fatal("GET performed creation-side work")
	}
}

func TestImportSessionQueryRecognizesPurgedSessionOnlyForItsOwner(t *testing.T) {
	h := admissionSetup(t)
	if _, err := h.pool.Exec(h.ctx, `INSERT INTO trading_deleted_resources VALUES ($1,'TRADING_IMPORT_SESSION',700,1)`, owner); err != nil {
		t.Fatal(err)
	}
	get := h.getSession(t)

	for _, tc := range []struct {
		owner string
		want  error
	}{
		{owner: request().OwnerID, want: importsession.ErrDeleted},
		{owner: "9007199254740994", want: importsession.ErrNotFound},
	} {
		view, err := get(h.ctx, importsession.Query{OwnerID: tc.owner, SessionID: "700"})
		if !errors.Is(err, tc.want) || view.ID != "" {
			t.Fatalf("GET error = %v, want %v with no projection", err, tc.want)
		}
	}
}
