// Package analyticsrevision serves published Revisions to Analysis input preparation.
package analyticsrevision

import (
	"context"
	"regexp"
	"strconv"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analyticsrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

var revisionID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

var _ query.Reader = (*Reader)(nil)

// Reader validates a request and reads each answer in its own transaction, so a caller may work
// between two pages without holding one open.
type Reader struct {
	withTx persistence.AnalyticsRevisionTx
}

func NewReader(withTx persistence.AnalyticsRevisionTx) *Reader { return &Reader{withTx: withTx} }

func (r *Reader) Revision(ctx context.Context, request query.Request) (query.Revision, error) {
	owner, err := r.parse(request)
	if err != nil {
		return query.Revision{}, err
	}

	var header persistence.AnalyticsRevisionHeader
	err = r.withTx(ctx, func(ctx context.Context, read persistence.AnalyticsRevisionReader) error {
		header, err = read.Revision(ctx, owner, request.RevisionID)
		return err
	})
	if err != nil {
		return query.Revision{}, err
	}

	pin := normalizationrun.ResultPin{
		SchemaVersion:            header.ResultSchemaVersion,
		HashSpecificationVersion: header.ResultHashSpecificationVersion,
	}
	if pin != normalizationrun.ResultPinV2 {
		return query.Revision{}, query.ErrUnsupported
	}

	return header.Revision, nil
}

func (r *Reader) Records(ctx context.Context, request query.PageRequest) ([]query.Record, error) {
	return page(ctx, r, request, persistence.AnalyticsRevisionReader.Records)
}

func (r *Reader) SourceReferences(ctx context.Context, request query.PageRequest) ([]query.SourceReference, error) {
	return page(ctx, r, request, persistence.AnalyticsRevisionReader.SourceReferences)
}

func (r *Reader) EngineInputs(ctx context.Context, request query.PageRequest) ([]query.EngineInput, error) {
	return page(ctx, r, request, persistence.AnalyticsRevisionReader.EngineInputs)
}

func page[T any](ctx context.Context, r *Reader, request query.PageRequest,
	read func(persistence.AnalyticsRevisionReader, context.Context, ident.OwnerID, string, string, int) ([]T, error),
) ([]T, error) {
	owner, err := r.parse(request.Request)
	if err != nil {
		return nil, err
	}
	if request.Size < 1 || request.Size > query.MaxPageSize {
		return nil, query.ErrInvalidArgument
	}

	var rows []T
	err = r.withTx(ctx, func(ctx context.Context, store persistence.AnalyticsRevisionReader) error {
		rows, err = read(store, ctx, owner, request.RevisionID, request.After, request.Size)
		return err
	})
	if err != nil {
		return nil, err
	}

	return rows, nil
}

func (r *Reader) parse(request query.Request) (ident.OwnerID, error) {
	if r == nil || r.withTx == nil {
		return 0, query.ErrUnavailable
	}

	owner, err := strconv.ParseInt(request.OwnerID, 10, 64)
	if err != nil || owner <= 0 || strconv.FormatInt(owner, 10) != request.OwnerID ||
		!revisionID.MatchString(request.RevisionID) {
		return 0, query.ErrInvalidArgument
	}

	return ident.OwnerID(owner), nil
}
