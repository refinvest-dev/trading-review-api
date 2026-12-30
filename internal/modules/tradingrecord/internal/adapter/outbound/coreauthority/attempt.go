package coreauthority

import (
	"context"
	"errors"
	"net/http/httptrace"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

// attempt follows one check, so that a failure can be reported without its error.
type attempt struct {
	started time.Time
	stage   atomic.Value // owneradmission.AuthorityStage; the transport dials on its own goroutine
	osError uint64
	status  int
}

func newAttempt() *attempt {
	a := &attempt{started: time.Now()}
	a.reach(owneradmission.AuthorityPrepare)
	return a
}

func (a *attempt) reach(stage owneradmission.AuthorityStage) { a.stage.Store(stage) }

// trace follows the connection of the request. The transport may look for a second connection when a reused
// one turns out to be closed, so the stage can go back to connect.
func (a *attempt) trace(ctx context.Context) context.Context {
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GetConn: func(string) { a.reach(owneradmission.AuthorityConnect) },
		TLSHandshakeStart: func() {
			// The request may already use a connection that another request gave back.
			a.stage.CompareAndSwap(owneradmission.AuthorityConnect, owneradmission.AuthorityTLS)
		},
		GotConn: func(httptrace.GotConnInfo) { a.reach(owneradmission.AuthorityResponse) },
	})
}

// fail keeps the number of an operating system error. The error itself is not kept.
func (a *attempt) fail(err error) {
	var number syscall.Errno
	if errors.As(err, &number) {
		a.osError = uint64(number)
	}
}

func (a *attempt) failure() owneradmission.AuthorityFailure {
	return owneradmission.AuthorityFailure{
		Stage: a.stage.Load().(owneradmission.AuthorityStage), OSErrorCode: a.osError, HTTPStatus: a.status,
		Elapsed: time.Since(a.started),
	}
}

// isFailure excludes a decision against the Member and a request that its caller gave up.
func isFailure(err error) bool {
	return err != nil && !errors.Is(err, owneradmission.ErrMemberDenied) && !errors.Is(err, context.Canceled)
}
