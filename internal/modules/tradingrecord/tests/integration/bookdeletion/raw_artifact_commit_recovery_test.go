package bookdeletion_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

func TestRawArtifactAdmissionCommitLossRecoversWithSameKey(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode int32
		sent bool
	}{
		{name: "committed response hidden", mode: postgres.CommitResponseHidden, sent: true},
		{name: "commit not sent", mode: postgres.CommitNotSent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setupRawAdmission(t)
			var wire *postgres.CommitWire
			var fault *postgres.CommitFaultConn
			config := f.db.Pool.Config()
			config.ConnConfig.Tracer = queryStart(func(data pgx.TraceQueryStartData) {
				if data.SQL == "commit" && fault == nil {
					fault = wire.Arm(tc.mode, nil)
				}
			})
			wire = postgres.OpenCommitWire(t, f.context, config)
			interruptedDB := f.db
			interruptedDB.Pool = wire.Pool
			interrupted := bindFixture(t, f.context, interruptedDB)

			r, err := interrupted.rawAdmission(t)(f.context, rawDelete, 7, rawRequestID)
			if !errors.Is(err, artifactdelete.ErrOutcomeUnknown) || r.ID != 0 || fault == nil ||
				!fault.Triggered() || fault.Sent() != tc.sent {
				t.Fatalf("commit transport fault did not yield an unknown outcome: %+v, %v", r, err)
			}
			if tc.sent && fault.Tag() != "COMMIT" {
				t.Fatal("PostgreSQL did not confirm COMMIT")
			}
			expectedID := rawRequestID
			if tc.sent {
				f.assertRawAdmitted(t, expectedID)
			} else {
				f.assertRawNotAdmitted(t)
				expectedID--
			}

			r, err = f.rawAdmission(t)(f.context, rawDelete, 7, rawRequestID-1)
			if err != nil || r.ID != expectedID || r.Generation != 5 {
				t.Fatalf("same key did not recover the expected request: %+v, %v", r, err)
			}
			f.assertRawAdmitted(t, expectedID)
		})
	}
}
