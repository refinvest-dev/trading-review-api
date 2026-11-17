package application

import (
	"context"

	ac "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/analysis/contract"
	rc "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/contract"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/workflow/port"
)

func analysisTarget(t rc.Target) ac.Target {
	return ac.Target{
		Actor:   t.Actor,
		Account: t.Account,
		Book:    t.Book,
	}
}

func Publish(ctx context.Context, within port.PublishTx, target rc.Target, generation int64, key string) error {
	return within(ctx, func(ctx context.Context, records rc.Publication, analyses ac.Publication) error {
		if err := records.Publish(ctx, target, generation, key+"-r"); err != nil {
			return err
		}

		return analyses.Publish(ctx, analysisTarget(target), generation, key+"-a", key+"-r")
	})
}

func Delete(ctx context.Context, within port.DeleteTx, target rc.Target, request string) error {
	return within(ctx, func(ctx context.Context, records rc.Deletion, analyses ac.Deletion) error {
		if err := records.Begin(ctx, target, request); err != nil {
			return err
		}

		count, err := analyses.Snapshot(ctx, analysisTarget(target), request)
		if err != nil {
			return err
		}

		return records.Seal(ctx, target, request, count)
	})
}

func Purge(ctx context.Context, within port.PurgeTx, target rc.Target, request string) error {
	return within(ctx, func(ctx context.Context, analyses ac.Cleanup) error {
		return analyses.Purge(ctx, analysisTarget(target), request)
	})
}

func DeleteRaw(ctx context.Context, within port.RawTx, target rc.Target, generation int64) error {
	return within(ctx, func(ctx context.Context, records rc.Raw) error { return records.DeleteRaw(ctx, target, generation) })
}
