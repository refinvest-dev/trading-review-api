// Package testsupport opens the Import store, use case, pin values and upload journals to integration tests
// that inject faults or share a fixture with other features. Only tests import it.
package testsupport

import (
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
)

type (
	CreationStore = port.ImportCreationStore
	PreparedPins  = pinport.PreparedSelection
)

var (
	NewStore               = postgres.New
	NewSessionReader       = postgres.NewSessionReader
	NewRawUploadJournal    = postgres.NewRawUploadJournal
	NewRawCandidateJournal = postgres.NewRawCandidateJournal
	LockMember             = postgres.LockMember
	NewService             = application.New

	ErrNoCreationReceipt = port.ErrNoCreationReceipt
)

// PreparePins binds one trusted profile as creation does, for tests that insert a Session directly.
func PreparePins(p command.PinProfile) (PreparedPins, error) {
	selection, err := importpins.Decode(domain.Policy{
		DataPolicyVersion:     p.DataPolicyVersion,
		RetentionPolicy:       p.RetentionPolicy,
		MaskingPolicyVersion:  p.MaskingPolicyVersion,
		EvidenceRetention:     p.EvidenceRetention,
		DeletionPolicyVersion: p.DeletionPolicyVersion,
	}, p.VersionSetJSON)
	if err != nil {
		return PreparedPins{}, err
	}
	values, err := pinport.NewPinnedValues(selection)
	if err != nil {
		return PreparedPins{}, err
	}
	archives, err := pinport.NewArchiveInputs([]byte(p.ManifestJSON), []byte(p.ApprovalEvidenceJSON), []byte(p.TermsSnapshotJSON))
	if err != nil {
		return PreparedPins{}, err
	}

	o := p.Origin
	return importpins.BindNative(values, pinport.NativeOrigin{
		HashRule: o.HashRule, ManifestSHA256: o.ManifestSHA256, ProfileID: o.ProfileID,
		EvidenceSHA256: o.EvidenceSHA256, TermsID: o.TermsID, TermsSHA256: o.TermsSHA256,
	}, archives)
}
