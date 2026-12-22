package artifactdeletion

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
)

var preparedCommand = artifactdelete.Command{OwnerID: 7, ArtifactID: 201, Key: "raw-delete"}

type preparedCalls struct {
	ids []int64
	ask int
}

func (c *preparedCalls) execute(replay artifactdelete.Receipt, second error) artifactdelete.Execute {
	return func(_ context.Context, cmd artifactdelete.Command, revision, requestID int64) (artifactdelete.Receipt, error) {
		c.ids = append(c.ids, requestID)
		if cmd != preparedCommand || revision != 9 {
			return artifactdelete.Receipt{}, errors.New("the command or revision changed between calls")
		}
		if requestID == 0 && replay.ID == 0 {
			return artifactdelete.Receipt{}, artifactdelete.ErrIDRequired
		}
		if requestID == 0 {
			return replay, nil
		}
		return artifactdelete.Receipt{ID: requestID}, second
	}
}

func (c *preparedCalls) nextID(id int64, err error) func(context.Context) (int64, error) {
	return func(context.Context) (int64, error) {
		c.ask++
		return id, err
	}
}

func TestPreparedRequestIDIsAllocatedOnlyForANewRequest(t *testing.T) {
	var calls preparedCalls
	receipt, err := WithPreparedRequestID(calls.execute(artifactdelete.Receipt{}, nil), calls.nextID(55, nil))(
		context.Background(), preparedCommand, 9)
	if err != nil || receipt.ID != 55 || calls.ask != 1 || !reflect.DeepEqual(calls.ids, []int64{0, 55}) {
		t.Fatalf("a new request must check first, then store with one ID: %+v %v %v", receipt, err, calls)
	}

	calls = preparedCalls{}
	replay := artifactdelete.Receipt{ID: 41}
	receipt, err = WithPreparedRequestID(calls.execute(replay, nil), calls.nextID(55, nil))(context.Background(), preparedCommand, 9)
	if err != nil || receipt.ID != 41 || calls.ask != 0 || !reflect.DeepEqual(calls.ids, []int64{0}) {
		t.Fatalf("a replay or bound key must not allocate an ID: %+v %v %v", receipt, err, calls)
	}
}

func TestPreparedRequestIDKeepsFailuresSeparate(t *testing.T) {
	for _, tc := range []struct {
		name    string
		first   error
		second  error
		next    func(*preparedCalls) func(context.Context) (int64, error)
		want    error
		allocs  int
		replays int
	}{
		{"allocator failure", nil, nil, func(c *preparedCalls) func(context.Context) (int64, error) {
			return c.nextID(0, errors.New("allocator detail"))
		}, artifactdelete.ErrUnavailable, 1, 1},
		{"allocator cancelled", nil, nil, func(c *preparedCalls) func(context.Context) (int64, error) {
			return c.nextID(0, context.Canceled)
		}, context.Canceled, 1, 1},
		{"allocator deadline", nil, nil, func(c *preparedCalls) func(context.Context) (int64, error) {
			return c.nextID(0, context.DeadlineExceeded)
		}, context.DeadlineExceeded, 1, 1},
		{"non-positive ID", nil, nil, func(c *preparedCalls) func(context.Context) (int64, error) {
			return c.nextID(0, nil)
		}, artifactdelete.ErrIntegrity, 1, 1},
		{"second call unknown", nil, artifactdelete.ErrOutcomeUnknown, func(c *preparedCalls) func(context.Context) (int64, error) {
			return c.nextID(55, nil)
		}, artifactdelete.ErrOutcomeUnknown, 1, 2},
		{"second call conflict", nil, artifactdelete.ErrConcurrent, func(c *preparedCalls) func(context.Context) (int64, error) {
			return c.nextID(55, nil)
		}, artifactdelete.ErrConcurrent, 1, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls preparedCalls
			receipt, err := WithPreparedRequestID(calls.execute(artifactdelete.Receipt{}, tc.second), tc.next(&calls))(
				context.Background(), preparedCommand, 9)
			if !errors.Is(err, tc.want) || calls.ask != tc.allocs || len(calls.ids) != tc.replays {
				t.Fatalf("unexpected result: %+v %v %v", receipt, err, calls)
			}
			if tc.want == artifactdelete.ErrUnavailable && err.Error() == "allocator detail" {
				t.Fatal("allocator detail leaked to the caller")
			}
		})
	}
}

func TestPreparedRequestIDDoesNotMaskTheFirstCallOutcome(t *testing.T) {
	for _, first := range []error{
		artifactdelete.ErrOutcomeUnknown, artifactdelete.ErrConflict, artifactdelete.ErrNotFound,
		artifactdelete.ErrDeleted, artifactdelete.ErrAuthorityDenied, artifactdelete.ErrInvalidArgument,
	} {
		allocated := false
		execute := func(context.Context, artifactdelete.Command, int64, int64) (artifactdelete.Receipt, error) {
			return artifactdelete.Receipt{}, first
		}
		_, err := WithPreparedRequestID(execute, func(context.Context) (int64, error) {
			allocated = true
			return 1, nil
		})(context.Background(), preparedCommand, 9)
		if !errors.Is(err, first) || allocated {
			t.Fatalf("%v must reach the caller before any ID is allocated: %v", first, err)
		}
	}
}
