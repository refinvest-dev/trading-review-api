package application

import (
	"context"
	"errors"
	"testing"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

// A failed preparation may hide that another request already used the key, so Execute checks once more.
func TestFailedPreparationChecksForAStoredSession(t *testing.T) {
	otherPolicy := request()
	otherPolicy.DataPolicyVersion = text("POLICY_V2")

	for _, test := range []struct {
		name   string
		cmd    command.Command
		change func(*creationRig)
		want   error
		steps  string
	}{
		{"pins", request(), func(r *creationRig) { r.fail["pins"] = errStep }, errStep, "pins"},
		{"unusable pins", request(), func(r *creationRig) { r.prepared = pinport.PreparedSelection{} },
			command.ErrIntegrity, "pins"},
		{"pins of another policy", otherPolicy, func(*creationRig) {}, command.ErrIntegrity, "pins"},
		{"ID", request(), func(r *creationRig) { r.fail["id"] = errStep }, errStep, "pins id"},
		{"invalid ID", request(), func(r *creationRig) { r.id = 0 }, command.ErrIntegrity, "pins id"},
	} {
		t.Run(test.name+" without a stored Session", func(t *testing.T) {
			r := newCreationRig(t)
			test.change(r)
			// The rollback also removes the provisional fence row.
			r.want(t, test.cmd, "", test.want, preflightMiss, test.steps, "begin fence parent rollback")
		})

		t.Run(test.name+" with a stored Session", func(t *testing.T) {
			r := newCreationRig(t)
			if test.cmd.DataPolicyVersion != nil {
				r.receipt.Pins = pinnedValues(t, func(s *pinport.Selection) {
					s.Policy.DataPolicyVersion = *test.cmd.DataPolicyVersion
				})
			}
			r.fence = r.replayOf(test.cmd)
			test.change(r)
			r.want(t, test.cmd, "21", nil, preflightMiss, test.steps, "begin fence parent receipt commit")
		})
	}
}

// What the check finds is more precise than the preparation error and replaces it.
func TestRecoveryFailureReplacesThePreparationError(t *testing.T) {
	errPreparation := errors.New("synthetic preparation failure")

	for _, test := range []struct {
		name   string
		change func(*creationRig)
		want   error
		steps  string
	}{
		{"begin", func(r *creationRig) { r.fail["begin#2"] = errStep }, errStep, "begin"},
		{"no store", func(r *creationRig) { r.noStore = 2 }, command.ErrUnavailable, "begin rollback"},
		{"fence", func(r *creationRig) { r.fail["fence"] = errStep }, errStep, "begin fence rollback"},
		{"parent", func(r *creationRig) { r.fail["parent#2"] = errStep }, errStep, "begin fence parent rollback"},
		{"deleted parent", func(r *creationRig) {
			r.before["fence"] = func() { r.parent.Status = lifecycle.DeletionPending }
		}, command.ErrDeleted, "begin fence parent rollback"},
		{"conflict", func(r *creationRig) {
			other := request()
			other.ReviewTimezone = "Asia/Seoul"
			r.fence = r.replayOf(other)
		}, command.ErrConflict, "begin fence parent receipt rollback"},
		{"unknown commit", func(r *creationRig) {
			r.fence = r.replayOf(request())
			r.fail["commit#2"] = command.ErrOutcomeUnknown
		}, command.ErrOutcomeUnknown, "begin fence parent receipt commit"},
		// Only an exact miss proves a clean rollback.
		{"miss with failed cleanup", func(r *creationRig) { r.fail["rollback"] = errStep }, errStep,
			"begin fence parent rollback"},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := newCreationRig(t)
			r.fail["pins"] = errPreparation
			test.change(r)

			err := r.want(t, request(), "", test.want, preflightMiss, "pins", test.steps)
			if errors.Is(err, errPreparation) {
				t.Fatal("preparation error hid the check", err)
			}
		})
	}
}

func TestRecoveryStaysWithinItsTimeBudget(t *testing.T) {
	t.Run("canceled request", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		r := newCreationRig(t)
		r.fail["pins"] = errStep
		r.before["pins"] = cancel
		r.wantContext(t, ctx, request(), "", context.Canceled, preflightMiss, "pins")
	})

	t.Run("request canceled during the check", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		r := newCreationRig(t)
		r.fail["pins"] = errStep
		r.before["fence"] = cancel
		r.wantContext(t, ctx, request(), "", context.Canceled,
			preflightMiss, "pins", "begin fence parent rollback")
	})

	t.Run("probe deadline", func(t *testing.T) {
		r := newCreationRig(t)
		r.fail["pins"] = errStep
		start := time.Now()
		r.want(t, request(), "", errStep, preflightMiss, "pins", "begin fence parent rollback")

		deadline, ok := r.probe.Deadline()
		if !ok || deadline.Before(start.Add(time.Minute)) || deadline.After(time.Now().Add(time.Minute)) {
			t.Fatal("probe did not use its own budget", deadline, ok)
		}
		if r.probe.Err() == nil {
			t.Fatal("probe context outlived the request")
		}
	})

	// A miss seen after the deadline does not prove that no Session is stored.
	t.Run("expired probe", func(t *testing.T) {
		r := newCreationRig(t)
		r.service.probeTimeout = time.Nanosecond
		r.fail["pins"] = errStep
		r.before["begin#2"] = func() { <-r.probe.Done() }

		err := r.want(t, request(), "", context.DeadlineExceeded, preflightMiss, "pins", "begin fence parent rollback")
		if errors.Is(err, errStep) || errors.Is(err, port.ErrNoCreationReceipt) {
			t.Fatal(err)
		}
	})
}
