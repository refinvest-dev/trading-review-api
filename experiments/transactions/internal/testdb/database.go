// Package testdb preserves the historical experiment fixture API.
package testdb

import (
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

type Database = postgres.Database

func Open(t *testing.T) Database { return postgres.Open(t) }
