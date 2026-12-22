package deletion

import (
	"context"
	"net/http"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/http/rawdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/http/subtreedelete"
)

// The constructors below prepare DELETE handlers for an admission that already
// checks delegation and authority. They mount no route; the Matches functions
// let the caller select a handler.

func NewAccountHTTP(admit owneradmission.DeleteAccount, timeout time.Duration) (http.Handler, error) {
	handler, err := subtreedelete.NewAccount(admit, timeout)
	if err != nil {
		return nil, err
	}

	return handler, nil
}

func NewBookHTTP(admit owneradmission.DeleteBook, timeout time.Duration) (http.Handler, error) {
	handler, err := subtreedelete.NewBook(admit, timeout)
	if err != nil {
		return nil, err
	}

	return handler, nil
}

func NewSessionHTTP(admit owneradmission.DeleteImportSession, timeout time.Duration) (http.Handler, error) {
	handler, err := subtreedelete.NewImportSession(admit, timeout)
	if err != nil {
		return nil, err
	}

	return handler, nil
}

func NewRawArtifactHTTP(
	admit func(context.Context, owneradmission.Request, func() (artifactdelete.Input, error)) (artifactdelete.Receipt, error),
	timeout time.Duration,
) (http.Handler, error) {
	handler, err := rawdelete.New(admit, timeout)
	if err != nil {
		return nil, err
	}

	return handler, nil
}

func MatchesAccount(r *http.Request) bool { return subtreedelete.MatchesAccount(r) }

func MatchesBook(r *http.Request) bool { return subtreedelete.MatchesBook(r) }

func MatchesSession(r *http.Request) bool { return subtreedelete.MatchesImportSession(r) }

func MatchesRawArtifact(r *http.Request) bool { return rawdelete.Matches(r) }
