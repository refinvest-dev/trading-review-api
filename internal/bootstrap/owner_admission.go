package bootstrap

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
)

// NewAuthenticatedOwnerQueries prepares the two reads; Main/HTTP mounting and secret provisioning are separate.
// Pool/Runner are borrowed. The owner drains/joins calls before close and pool shutdown.
func NewAuthenticatedOwnerQueries(pool *pgxpool.Pool, runner *database.Runner, options tradingrecord.OwnerQueryAdmissionOptions) (owneradmission.Queries, func(), error) {
	queries, err := NewOwnerQueries(pool, runner)
	if err != nil {
		return nil, nil, owneradmission.ErrConfig
	}
	return tradingrecord.NewOwnerQueryAdmission(options, queries.Account, queries.Book)
}

// NewOwnerQueryHTTP borrows pool/Runner and owns the prepared authority client's cleanup.
// The caller drains/joins HTTP requests before close; Main and TLS listener activation are separate.
func NewOwnerQueryHTTP(pool *pgxpool.Pool, runner *database.Runner, options tradingrecord.OwnerQueryAdmissionOptions) (http.Handler, func(), error) {
	queries, err := NewOwnerQueries(pool, runner)
	if err != nil {
		return nil, nil, owneradmission.ErrConfig
	}
	return tradingrecord.NewOwnerQueryHTTP(options, queries.Account, queries.Book)
}

// newOwnerRuntimeHTTP uses one Gate, authority client and in-flight window for the selected operations.
func newOwnerRuntimeHTTP(
	startup context.Context, pool *pgxpool.Pool, runner *database.Runner, selection ownerRuntime, pins config.ImportPins,
) (http.Handler, func(), error) {
	if !selection.metadataEnabled && !selection.accountListEnabled && !selection.bookListEnabled && !selection.accountCreateEnabled && !selection.bookCreateEnabled && !selection.importCreateEnabled {
		return nil, nil, owneradmission.ErrConfig
	}

	var account func(context.Context, ownerquery.Request) (ownerquery.Account, error)
	var book func(context.Context, ownerquery.Request) (ownerquery.Book, error)
	if selection.metadataEnabled {
		queries, err := NewOwnerQueries(pool, runner)
		if err != nil {
			return nil, nil, owneradmission.ErrConfig
		}
		account, book = queries.Account, queries.Book
	}

	records, err := tradingrecord.New(pool)
	if err != nil {
		return nil, nil, owneradmission.ErrConfig
	}
	var nextAccountID, nextBookID func(context.Context) (int64, error)
	var importAdmission *tradingrecord.ImportAdmissionOptions
	if selection.accountCreateEnabled || selection.bookCreateEnabled || selection.importCreateEnabled {
		allocator, err := identity.NewSnowflake(pool, runner, selection.snowflakeNode, selection.snowflakeTimeout)
		if err != nil {
			return nil, nil, err
		}
		if selection.accountCreateEnabled {
			nextAccountID = allocator.Next
		}
		if selection.bookCreateEnabled {
			nextBookID = allocator.Next
		}
		if selection.importCreateEnabled {
			importAdmission, err = prepareImportCreateRuntime(startup, selection, pins, allocator.Next)
			if err != nil {
				return nil, nil, err
			}
		}
	}
	return records.NewOwnerRuntimeHTTP(runner, selection.admission, account, book, tradingrecord.OwnerListSelection{
		Accounts: selection.accountListEnabled,
		Books:    selection.bookListEnabled,
	}, nextAccountID, nextBookID, importAdmission)
}
