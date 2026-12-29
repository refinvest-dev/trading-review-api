package delegation_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importretry"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ledgerrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

func uploadBody(u *useCase) importartifact.ReadUpload {
	return func(context.Context) (importartifact.UploadInput, io.Reader, error) {
		u.inputs++
		return importartifact.UploadInput{}, nil, nil
	}
}

func operationNamed(t *testing.T, name string) operation {
	t.Helper()
	for _, op := range operations {
		if op.name == name {
			return op
		}
	}
	t.Fatalf("unknown operation %q", name)
	return operation{}
}

// A write that may have committed is told as such, even when the request ended meanwhile.
func TestUnknownOutcomeSurvivesTheEndOfTheRequest(t *testing.T) {
	for _, tc := range []struct {
		operation string
		outcome   error
	}{
		{"create Account", accountcreate.ErrOutcomeUnknown},
		{"create Book", bookcreate.ErrOutcomeUnknown},
		{"delete Book", bookdelete.ErrOutcomeUnknown},
		{"delete Account", accountdelete.ErrOutcomeUnknown},
		{"create Import", importcreate.ErrOutcomeUnknown},
		{"validate Import", importvalidate.ErrOutcomeUnknown},
		{"retry Import", importretry.ErrOutcomeUnknown},
		{"upload artifact", importartifact.ErrOutcomeUnknown},
		{"upload artifact", importartifact.ErrBodyDeadline},
		{"delete artifact", artifactdelete.ErrOutcomeUnknown},
		{"delete ImportSession", sessiondelete.ErrOutcomeUnknown},
	} {
		t.Run(tc.operation+"/"+tc.outcome.Error(), func(t *testing.T) {
			op := operationNamed(t, tc.operation)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			u := &useCase{}
			gate := openGate(t, operationOptions(t, u, op))

			u.answer = func() error {
				cancel()
				return tc.outcome
			}
			if err := op.call(ctx, gate, op.request(t), u); !errors.Is(err, tc.outcome) {
				t.Fatalf("the unknown outcome was replaced: %v", err)
			}
		})
	}
}

func TestOtherErrorsGiveWayToTheEndOfTheRequest(t *testing.T) {
	for _, op := range operations {
		t.Run(op.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			u := &useCase{}
			gate := openGate(t, operationOptions(t, u, op))

			u.answer = func() error {
				cancel()
				return errors.New("driver secret")
			}
			if err := op.call(ctx, gate, op.request(t), u); !errors.Is(err, context.Canceled) {
				t.Fatalf("the cancellation was not reported: %v", err)
			}
		})
	}
}

// The reads hide an error they do not know. The other operations leave it to their HTTP adapter.
func TestUnclassifiedErrorOfEachOperation(t *testing.T) {
	unknown := errors.New("driver secret")
	hidden := map[string]error{
		"read Account":        ownerquery.ErrUnavailable,
		"read Book":           ownerquery.ErrUnavailable,
		"list Accounts":       ownerquery.ErrUnavailable,
		"list Books":          ownerquery.ErrUnavailable,
		"get ImportSession":   importsession.ErrIntegrity,
		"list ImportSessions": importsession.ErrIntegrity,

		"get LedgerRevision":   ledgerrevision.ErrIntegrity,
		"list LedgerRevisions": ledgerrevision.ErrIntegrity,
	}
	for _, op := range operations {
		t.Run(op.name, func(t *testing.T) {
			u := &useCase{answer: func() error { return unknown }}
			gate := openGate(t, operationOptions(t, u, op))

			err := op.call(context.Background(), gate, op.request(t), u)
			want, isHidden := hidden[op.name]
			if !isHidden {
				want = unknown
			}
			if !errors.Is(err, want) || isHidden && errors.Is(err, unknown) {
				t.Fatalf("got %v, want %v", err, want)
			}
		})
	}
}

func TestKnownErrorIsReturnedWithoutItsDetails(t *testing.T) {
	op := operationNamed(t, "read Account")
	detailed := func(known error) error { return fmt.Errorf("driver secret: %w", known) }

	t.Run("authority", func(t *testing.T) {
		u := &useCase{}
		o := operationOptions(t, u, op)
		o.Check = func(context.Context, authority.Expected) (authority.Decision, error) {
			return authority.Decision{}, detailed(owneradmission.ErrMemberDenied)
		}
		if err := op.call(context.Background(), openGate(t, o), op.request(t), u); err != owneradmission.ErrMemberDenied {
			t.Fatalf("got %v", err)
		}
	})

	t.Run("read", func(t *testing.T) {
		u := &useCase{answer: func() error { return detailed(ownerquery.ErrNotFound) }}
		gate := openGate(t, operationOptions(t, u, op))
		if err := op.call(context.Background(), gate, op.request(t), u); err != ownerquery.ErrNotFound {
			t.Fatalf("got %v", err)
		}
	})
}

func TestImportReadsKeepTheirOwnErrors(t *testing.T) {
	for _, name := range []string{"get ImportSession", "list ImportSessions"} {
		for _, known := range []error{
			importsession.ErrInvalidArgument, importsession.ErrNotFound, importsession.ErrDeleted, importsession.ErrUnavailable,
		} {
			t.Run(name+"/"+known.Error(), func(t *testing.T) {
				op := operationNamed(t, name)
				u := &useCase{answer: func() error { return known }}
				gate := openGate(t, operationOptions(t, u, op))

				if err := op.call(context.Background(), gate, op.request(t), u); !errors.Is(err, known) {
					t.Fatalf("got %v, want %v", err, known)
				}
			})
		}
	}
}

func TestRequestEndStopsTheNextStep(t *testing.T) {
	op := operationNamed(t, "create Account")

	t.Run("before the authority check", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		u := &useCase{}
		o := operationOptions(t, u, op)
		o.Now = func() time.Time {
			cancel()
			return time.Unix(now, 0)
		}
		o.Check = unexpectedCheck(t)
		gate := openGate(t, o)

		if err := op.call(ctx, gate, op.request(t), u); !errors.Is(err, context.Canceled) || u.inputs != 0 {
			t.Fatalf("a cancelled request went on: %+v, %v", u, err)
		}
	})

	t.Run("after the authority check", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		u := &useCase{}
		o := operationOptions(t, u, op)
		o.Check = func(_ context.Context, e authority.Expected) (authority.Decision, error) {
			cancel()
			return authority.Decision{MemberID: e.Subject, PolicyRevision: "7"}, nil
		}
		gate := openGate(t, o)

		if err := op.call(ctx, gate, op.request(t), u); !errors.Is(err, context.Canceled) || u.inputs != 0 {
			t.Fatalf("a cancelled request read its input: %+v, %v", u, err)
		}
	})

	t.Run("at the request budget", func(t *testing.T) {
		u := &useCase{}
		o := operationOptions(t, u, op)
		o.Timeout = 20 * time.Millisecond
		o.Check = func(ctx context.Context, _ authority.Expected) (authority.Decision, error) {
			select {
			case <-ctx.Done():
				return authority.Decision{}, ctx.Err()
			case <-time.After(5 * time.Second):
				return authority.Decision{}, owneradmission.ErrAuthorityUnavailable
			}
		}
		gate := openGate(t, o)

		if err := op.call(context.Background(), gate, op.request(t), u); !errors.Is(err, context.DeadlineExceeded) || u.inputs != 0 {
			t.Fatalf("the request outlived its budget: %+v, %v", u, err)
		}
	})
}
