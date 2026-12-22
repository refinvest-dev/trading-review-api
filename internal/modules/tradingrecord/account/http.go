package account

import (
	"context"
	"net/http"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/account/internal/adapter/http/accountcreate"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

// NewCreateHTTP prepares the POST handler for an admission that already checks
// delegation and authority. It mounts no route.
func NewCreateHTTP(
	create func(context.Context, owneradmission.Request, func() (command.Command, error)) (command.Result, error),
	timeout time.Duration,
) http.Handler {
	return accountcreate.New(create, timeout)
}

// MatchesCreate reports whether the request is the Account creation operation.
func MatchesCreate(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == accountcreate.Path
}
