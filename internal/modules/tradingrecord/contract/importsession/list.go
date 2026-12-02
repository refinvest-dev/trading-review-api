package importsession

import "context"

const (
	MaxPage     = 1<<31 - 1
	MaxPageSize = 100
)

type ListQuery struct {
	// OwnerID must come from a caller that has checked current Member authority.
	OwnerID string
	BookID  string
	// Page and Size are normalized by the caller before invoking the Query.
	Page int64
	Size int32
}

type Page struct {
	Items []SessionView
	Page  int64
	Size  int32
	Total int64
}

type List func(context.Context, ListQuery) (Page, error)
