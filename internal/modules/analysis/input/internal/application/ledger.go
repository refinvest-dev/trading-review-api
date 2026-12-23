package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"regexp"
	"slices"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/analyticsinput"
	revision "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analyticsrevision"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

const (
	ledgerSchema = "TRADING_ANALYTICS_LEDGER_INPUT_V1"
	// supplementSchema is the version the published section hash of the engine inputs was computed with.
	supplementSchema = "TRADING_ANALYTICS_INPUT_SUPPLEMENT_V1"
)

var sha256Text = regexp.MustCompile(`^[0-9a-f]{64}$`)

// writeLedger writes AnalyticsLedgerInputV1 with its properties in canonical order, one page at a time.
func (b *Builder) writeLedger(ctx context.Context, out *file, request revision.Request, header revision.Revision,
	published manifest,
) error {
	if header.CanonicalSchemaVersion == "" || header.ReviewUnitSchemaVersion == "" {
		return contract.ErrIntegrity
	}

	out.text(`{"canonicalRecords":`)
	referenced, err := b.writeRecords(ctx, out, request, header)
	if err != nil {
		return err
	}
	descriptors, err := descriptors(header.Instruments, referenced)
	if err != nil {
		return err
	}

	for _, property := range []struct {
		name  string
		value any
	}{
		{`,"canonicalSchemaVersion":`, header.CanonicalSchemaVersion},
		{`,"instrumentDescriptors":`, descriptors},
		{`,"ledgerContentHash":`, header.LedgerContentHash},
		{`,"ledgerRevisionId":`, header.ID},
	} {
		out.text(property.name)
		if err := out.value(property.value); err != nil {
			return err
		}
	}

	out.text(`,"reviewUnitEngineInputs":`)
	if err := b.writeEngineInputs(ctx, out, request, header, published); err != nil {
		return err
	}

	out.text(`,"reviewUnitSchemaVersion":`)
	if err := out.value(header.ReviewUnitSchemaVersion); err != nil {
		return err
	}

	out.text(`,"schemaVersion":"` + ledgerSchema + `","sourceEvidenceReferences":`)
	if err := b.writeReferences(ctx, out, request, header); err != nil {
		return err
	}

	out.text(`}`)
	if out.err != nil {
		return failure(out.err)
	}

	return nil
}

// writeRecords writes the records, recomputes ledgerContentHash over them without recordHash and returns
// the instruments they refer to.
func (b *Builder) writeRecords(ctx context.Context, out *file, request revision.Request, header revision.Revision) (
	map[string]bool, error,
) {
	referenced := map[string]bool{}
	digest := sha256.New()
	array := newArray(out, digest)

	err := eachRow(ctx, request, b.pageSize, b.revisions.Records,
		func(record revision.Record) string { return record.RecordID },
		func(record revision.Record) error {
			value, err := object(record.JSON)
			if err != nil {
				return err
			}
			instrument, _ := value["instrumentId"].(string)
			if value["recordId"] != record.RecordID {
				return contract.ErrIntegrity
			}
			if value["sourceEvidenceSnapshotId"] != record.SnapshotID || instrument == "" {
				return contract.ErrEvidenceReference
			}
			referenced[instrument] = true

			if err := array.write(value); err != nil {
				return err
			}
			delete(value, "recordHash")

			return array.hash(value)
		})
	if err != nil {
		return nil, err
	}
	array.close()

	if array.count != header.CanonicalRecordCount || hex.EncodeToString(digest.Sum(nil)) != header.LedgerContentHash {
		return nil, contract.ErrIntegrity
	}

	return referenced, nil
}

// writeEngineInputs copies the published rows, one for every review unit of the manifest, and recomputes
// the Revision's supplement section hash over them.
func (b *Builder) writeEngineInputs(ctx context.Context, out *file, request revision.Request,
	header revision.Revision, published manifest,
) error {
	digest := sha256.New()
	digest.Write([]byte(`{"reviewUnitEngineInputs":`))
	array := newArray(out, digest)

	err := eachRow(ctx, request, b.pageSize, b.revisions.EngineInputs,
		func(row revision.EngineInput) string { return row.ReviewUnitID },
		func(row revision.EngineInput) error {
			value, err := object(row.JSON)
			if err != nil {
				return err
			}
			if value["reviewUnitId"] != row.ReviewUnitID {
				return contract.ErrIntegrity
			}
			if !published.units[row.ReviewUnitID] {
				return contract.ErrEvidenceReference
			}
			if err := array.write(value); err != nil {
				return err
			}

			return array.hash(value)
		})
	if err != nil {
		return err
	}
	array.close()
	digest.Write([]byte(`,"schemaVersion":"` + supplementSchema + `"}`))

	if array.count != header.ReviewUnitCount || hex.EncodeToString(digest.Sum(nil)) != header.SupplementHash {
		return contract.ErrIntegrity
	}

	return nil
}

// writeReferences writes one evidence reference per record, in record order.
func (b *Builder) writeReferences(ctx context.Context, out *file, request revision.Request,
	header revision.Revision,
) error {
	array := newArray(out, nil)

	err := eachRow(ctx, request, b.pageSize, b.revisions.SourceReferences,
		func(reference revision.SourceReference) string { return reference.RecordID },
		func(reference revision.SourceReference) error {
			if reference.SnapshotID == "" || reference.CoreArtifactID == "" || reference.SourceRowNumber < 1 ||
				!sha256Text.MatchString(reference.SourceRowHash) {
				return contract.ErrEvidenceReference
			}

			return array.write(map[string]any{
				"snapshotId": reference.SnapshotID, "recordId": reference.RecordID,
				"coreArtifactId": reference.CoreArtifactID, "sourceRowNumber": count(reference.SourceRowNumber),
				"sourceRowHash": reference.SourceRowHash,
			})
		})
	if err != nil {
		return err
	}
	array.close()

	if array.count != header.CanonicalRecordCount {
		return contract.ErrIntegrity
	}

	return nil
}

// descriptors are the pinned terms of the referenced instruments, ordered by instrument ID. The source
// symbol of this dialect is the venue symbol.
func descriptors(terms []revision.Instrument, referenced map[string]bool) ([]any, error) {
	byID := make(map[string]revision.Instrument, len(terms))
	for _, term := range terms {
		if _, duplicate := byID[term.InstrumentID]; duplicate {
			return nil, contract.ErrIntegrity
		}
		byID[term.InstrumentID] = term
	}

	ids := make([]string, 0, len(referenced))
	for id := range referenced {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, canonicaljson.CompareUTF16)

	out := make([]any, len(ids))
	for i, id := range ids {
		term, ok := byID[id]
		if !ok {
			return nil, contract.ErrEvidenceReference
		}
		out[i] = map[string]any{
			"instrumentId": id, "sourceSymbol": term.VenueSymbol, "venueSymbol": term.VenueSymbol,
			"settlementAsset": term.SettlementAsset, "quantityStep": term.QuantityStep,
			"priceTick": term.PriceTick, "contractMultiplier": term.ContractMultiplier,
			"settlementPrecision":    count(term.SettlementPrecision),
			"instrumentTermsVersion": term.TermsVersion,
		}
	}

	return out, nil
}

// eachRow visits a collection page by page and requires its keys to ascend in canonical order.
func eachRow[T any](ctx context.Context, request revision.Request, size int,
	read func(context.Context, revision.PageRequest) ([]T, error), key func(T) string, accept func(T) error,
) error {
	after := ""
	for {
		rows, err := read(ctx, revision.PageRequest{Request: request, After: after, Size: size})
		if err != nil {
			return failure(err)
		}
		if len(rows) > size {
			return contract.ErrIntegrity
		}
		for _, row := range rows {
			next := key(row)
			if next == "" || (after != "" && canonicaljson.CompareUTF16(after, next) >= 0) {
				return contract.ErrIntegrity
			}
			after = next
			if err := accept(row); err != nil {
				return err
			}
		}
		if len(rows) < size {
			return nil
		}
	}
}

// array writes a canonical array element by element and, when it has a digest, hashes a projection of it.
type array struct {
	out    *file
	digest hash.Hash
	count  int64
}

func newArray(out *file, digest hash.Hash) *array {
	out.text("[")
	if digest != nil {
		digest.Write([]byte("["))
	}
	return &array{out: out, digest: digest}
}

func (a *array) write(value any) error {
	if a.count > 0 {
		a.out.text(",")
		if a.digest != nil {
			a.digest.Write([]byte(","))
		}
	}
	a.count++

	if err := a.out.value(value); err != nil {
		return err
	}
	if a.out.err != nil {
		return failure(a.out.err)
	}

	return nil
}

// hash adds the projection of the element written last to the digest.
func (a *array) hash(value any) error {
	raw, err := canonicaljson.Marshal(value)
	if err != nil {
		return contract.ErrIntegrity
	}
	a.digest.Write(raw)
	return nil
}

func (a *array) close() {
	a.out.text("]")
	if a.digest != nil {
		a.digest.Write([]byte("]"))
	}
}

func object(raw []byte) (map[string]any, error) {
	decoded, err := canonicaljson.Decode(string(raw))
	if err != nil {
		return nil, contract.ErrIntegrity
	}
	value, ok := decoded.(map[string]any)
	if !ok {
		return nil, contract.ErrIntegrity
	}

	return value, nil
}
