package bookdeletion_test

import (
	"errors"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// Parent execution does not compare delegations yet. Until it does, a parent
// with a delegated Session must stop before it purges anything.
func TestBookWithADelegatedSessionStopsBeforeAnyPurge(t *testing.T) {
	f := setupSessionAdmission(t)
	if _, err := f.sessionAdmission(t)(f.context, sessionDelete, 7); err != nil {
		t.Fatal("admit Session deletion:", err)
	}
	f.admitBookAfterRaw(t)

	worker, lease := claimRuntimePlan(t, f)
	seedTemporaryCopyProofs(t, f)
	if _, err := worker.VerifyComputeRuntime(f.context, lease); !errors.Is(err, bookdelete.ErrIntegrity) {
		t.Fatalf("Book execution passed a delegated Session: %v", err)
	}
	f.assertRawCondition(t, `
SELECT EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=101)
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`, requestID)
}

func TestAccountWithADelegatedSessionStopsBeforeAnyPurge(t *testing.T) {
	f := setupSessionAdmission(t)
	f.installAccountAdmission(t)
	if _, err := f.sessionAdmission(t)(f.context, sessionDelete, 7); err != nil {
		t.Fatal("admit Session deletion:", err)
	}
	f.admitAccountForWorker(t)

	worker, lease := startAccountNormalization(t, f)
	f.seedAccountItemProofs(t)
	if _, err := worker.VerifyComputeRuntime(f.context, lease); !errors.Is(err, accountdelete.ErrIntegrity) {
		t.Fatalf("Account execution passed a delegated Session: %v", err)
	}
	f.assertRawCondition(t, `
SELECT EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=101)
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`, accountRequestID)
}
