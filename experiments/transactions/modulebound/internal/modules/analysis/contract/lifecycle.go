package contract

import "context"

type Target struct{ Actor, Account, Book string }
type Publication interface {
	Publish(context.Context, Target, int64, string, string) error
}
type Deletion interface {
	Snapshot(context.Context, Target, string) (int64, error)
}
type Cleanup interface {
	Purge(context.Context, Target, string) error
}
