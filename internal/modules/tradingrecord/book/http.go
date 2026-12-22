package book

import (
	"context"
	"net/http"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book/internal/adapter/http/bookcreate"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

// NewCreateHTTP prepares the POST handler for an admission that already checks
// delegation and authority. It mounts no route.
func NewCreateHTTP(
	create func(context.Context, owneradmission.Request, func() (command.Command, error)) (command.Result, error),
	timeout time.Duration,
) http.Handler {
	return bookcreate.New(create, timeout)
}

// MatchesCreate reports whether the request is the Book creation operation.
func MatchesCreate(r *http.Request) bool {
	return bookcreate.Matches(r)
}
