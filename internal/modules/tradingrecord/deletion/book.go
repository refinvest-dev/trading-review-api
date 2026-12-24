// Package deletion assembles the Record side of Account, Book, ImportSession and
// raw artifact deletion. It borrows the pool and scope of its caller (ADR-0008).
package deletion

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/compute"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/postgres/bookdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/application/bookdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// BindBook supplies the Record participant for an existing Workflow transaction.
func BindBook(pool *pgxpool.Pool, scope *database.Scope) bookdelete.Admission {
	return bookdeletion.Bind(store.New(pool, scope))
}

func BindCompletedBookVerification(pool *pgxpool.Pool, scope *database.Scope) bookdelete.VerifyCompletedBook {
	return store.New(pool, scope).VerifyCompletedEvidence
}

func BindReprocessingBookInventory(pool *pgxpool.Pool, scope *database.Scope) bookdelete.CaptureBookInventory {
	return store.New(pool, scope).CaptureReprocessing
}

// BindBookExecution supplies the Record steps of an admitted Book deletion. The
// steps call Analysis for the captured Runs inside the same transaction.
func BindBookExecution(pool *pgxpool.Pool, scope *database.Scope, runs bookdelete.AnalysisRuns) bookdelete.Execution {
	return bookExecution(store.NewExecution(pool, scope, runs))
}

// The store's kind decides which request the steps claim and fence.
func bookExecution(execution *store.Store) bookdelete.Execution {
	return bookdelete.Execution{
		Claim:                 execution.Claim,
		LoadCheckpoints:       execution.LoadCheckpoints,
		BeginCancellation:     execution.BeginCancellation,
		PlanNormalization:     execution.PlanNormalization,
		FinishNormalization:   execution.FinishNormalization,
		PlanAnalysisRuntime:   execution.PlanAnalysisRuntime,
		FinishAnalysisRuntime: execution.FinishAnalysisRuntime,
		PlanRunCopy:           execution.PlanRunCopy,
		FinishRunCopy:         execution.FinishRunCopy,
		PlanSessionCopy:       execution.PlanSessionCopy,
		FinishSessionCopy:     execution.FinishSessionCopy,
		PlanArtifactCopy:      execution.PlanArtifactCopy,
		FinishArtifactCopy:    execution.FinishArtifactCopy,
		PlanLegacyCopy:        execution.PlanLegacyCopy,
		FinishLegacyCopy:      execution.FinishLegacyCopy,
		VerifyTemporaryCopies: execution.VerifyTemporaryCopies,
		VerifyComputeRuntime:  execution.VerifyComputeRuntime,
		BeginPrimaryPurge:     execution.BeginPrimaryPurge,
		PurgePrimary:          execution.PurgePrimary,
		BeginObjectPurge:      execution.BeginObjectPurge,
		PlanRawObject:         execution.PlanRawObject,
		FinishRawObject:       execution.FinishRawObject,
		VerifyRawStorage:      execution.VerifyRawStorage,
		Complete:              execution.Complete,
		RecordFailure:         execution.RecordFailure,
	}
}

type NormalizationOptions = compute.Options

func PrepareNormalizationPurge(options NormalizationOptions) (bookdelete.PurgeNormalization, func(), error) {
	client, err := compute.New(options)
	if err != nil {
		return nil, nil, err
	}
	return client.Purge, client.Close, nil
}
