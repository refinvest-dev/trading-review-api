package composition

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	compute "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/compute/deletion"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/workspace"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/bookdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func BindBookDeletion(pool *pgxpool.Pool, scope *database.Scope) bookdelete.Admission {
	return bookdeletion.Bind(store.New(pool, scope))
}

func BindCompletedBookVerification(pool *pgxpool.Pool, scope *database.Scope) bookdelete.VerifyCompletedBook {
	return store.New(pool, scope).VerifyCompletedEvidence
}

func BindReprocessingBookInventory(pool *pgxpool.Pool, scope *database.Scope) bookdelete.CaptureBookInventory {
	return store.New(pool, scope).CaptureReprocessing
}

func BindBookDeletionExecution(pool *pgxpool.Pool, scope *database.Scope) bookdelete.Execution {
	return deletionExecution(store.New(pool, scope))
}

// The store's kind decides which request the steps claim and fence.
func deletionExecution(execution *store.Store) bookdelete.Execution {
	return bookdelete.Execution{
		Claim:                 execution.Claim,
		LoadCheckpoints:       execution.LoadCheckpoints,
		BeginCancellation:     execution.BeginCancellation,
		PlanNormalization:     execution.PlanNormalization,
		FinishNormalization:   execution.FinishNormalization,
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

func PrepareRunCopyPurge(root string) (bookdelete.PurgeRunCopy, func(), error) {
	workspaces, err := workspace.Open(root)
	if err != nil {
		return nil, nil, err
	}
	return workspaces.PurgeRun, workspaces.Close, nil
}

type NormalizationDeletionOptions = compute.Options

func PrepareNormalizationDeletion(options NormalizationDeletionOptions) (bookdelete.PurgeNormalization, func(), error) {
	client, err := compute.New(options)
	if err != nil {
		return nil, nil, err
	}
	return client.Purge, client.Close, nil
}
