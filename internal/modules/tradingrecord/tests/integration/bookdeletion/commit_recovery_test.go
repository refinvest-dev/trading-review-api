package bookdeletion_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

type queryStart func(pgx.TraceQueryStartData)

func (trace queryStart) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	trace(data)
	return ctx
}

func (queryStart) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestAdmitBookCommitLossRecoversWithOriginalKey(t *testing.T) {
	tests := []struct {
		name     string
		mode     int32
		retryID  int64
		expected int64
	}{
		{name: "committed response hidden", mode: postgres.CommitResponseHidden, expected: requestID},
		{name: "commit not sent", mode: postgres.CommitNotSent, retryID: requestID - 1, expected: requestID - 1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := setupWrite(t)
			f.loseAdmissionCommit(t, tc.mode)

			// Observe durable state on a separate pool before replay starts.
			if tc.mode == postgres.CommitResponseHidden {
				f.assertAdmittedWorkset(t, requestID)
			} else {
				f.assertNoAdmission(t)
			}

			recovered, err := deletion.AdmitBook(f.context, f.runAdmission(tc.retryID != 0), freshBookDelete, 7, tc.retryID)
			if err != nil || recovered.ID != tc.expected || recovered.Generation != 1 ||
				recovered.State != "REQUESTED" || recovered.Affected.SnapshotStatus != "REQUEST_TIME_SNAPSHOT" {
				t.Fatalf("same key did not recover the expected request: %+v, %v", recovered, err)
			}

			replayed, err := deletion.AdmitBook(f.context, f.runAdmission(false), freshBookDelete, 7, 0)
			if err != nil || !reflect.DeepEqual(recovered, replayed) {
				t.Fatalf("second retry did not replay the same receipt: %+v, %v", replayed, err)
			}
			f.assertAdmittedWorkset(t, tc.expected)
		})
	}
}

func (f fixture) loseAdmissionCommit(t *testing.T, mode int32) {
	t.Helper()

	var wire *postgres.CommitWire
	var fault *postgres.CommitFaultConn
	config := f.db.Pool.Config()
	config.ConnConfig.Tracer = queryStart(func(data pgx.TraceQueryStartData) {
		// This pool runs just the deletion admission. Arm after its callback SQL.
		if data.SQL == "commit" && fault == nil {
			fault = wire.Arm(mode, nil)
		}
	})
	wire = postgres.OpenCommitWire(t, f.context, config)
	db := f.db
	db.Pool = wire.Pool
	interrupted := bindFixture(t, f.context, db)

	receipt, err := deletion.AdmitBook(f.context, interrupted.runAdmission(true), freshBookDelete, 7, requestID)
	if !errors.Is(err, database.ErrCommitUnknown) || !reflect.DeepEqual(receipt, bookdelete.Receipt{}) {
		t.Fatalf("interrupted COMMIT did not report an unknown outcome with an empty receipt: %+v, %v", receipt, err)
	}

	sent := mode == postgres.CommitResponseHidden
	if fault == nil || !fault.Triggered() || fault.Sent() != sent {
		t.Fatal("requested COMMIT transport failure was not exercised")
	}
	if sent && fault.Tag() != "COMMIT" {
		t.Fatal("PostgreSQL did not confirm the original COMMIT")
	}
}
