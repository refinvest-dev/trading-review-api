package importpins

import (
	"context"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
)

const maxApprovalBytes = 262144

type approvalRecord struct {
	Version int    `json:"schemaVersion"`
	ID      string `json:"approvalID"`
	Release string `json:"expectedReleaseSha256"`
	Builds  struct {
		Producer string `json:"producerArtifactSha256"`
		Reader   string `json:"readerArtifactSha256"`
		Compute  string `json:"computeArtifactSha256"`
	} `json:"buildBindings"`
	Bindings []struct {
		Profile string            `json:"profileID"`
		Policy  map[string]string `json:"policy"`
		RawPin  string            `json:"versionSetJSON"`
		Terms   supplyTermsRef    `json:"termsSnapshot"`
		Report  string            `json:"supportReportSha256"`
	} `json:"approvedBindings"`
}

// The approval authority is external. This verifier only compares its protected
// record with the complete candidate tuple; it does not approve its own inputs.
type approvalVerifier struct {
	approved map[string]command.PinSupportBinding
	seen     map[string]bool
}

func decodeApproval(ctx context.Context, raw string, schemas supplySchemas, expected string, actual command.PinBuildBindings) (*approvalVerifier, error) {
	var record approvalRecord
	if err := schemas.decode(ctx, "approval", raw, &record); err != nil {
		return nil, err
	}
	builds := command.PinBuildBindings{ProducerSHA256: record.Builds.Producer, ReaderSHA256: record.Builds.Reader, ComputeSHA256: record.Builds.Compute}
	if record.Release != expected || builds != actual {
		return nil, ErrSupplyTrust
	}
	verifier := &approvalVerifier{approved: map[string]command.PinSupportBinding{}, seen: map[string]bool{}}
	policies := map[string]bool{}
	for _, entry := range record.Bindings {
		policy := importing.Policy{
			DataPolicyVersion: entry.Policy["dataPolicyVersion"], RetentionPolicy: entry.Policy["retentionPolicy"],
			MaskingPolicyVersion: entry.Policy["maskingPolicyVersion"], EvidenceRetention: entry.Policy["evidenceRetention"],
			DeletionPolicyVersion: entry.Policy["deletionPolicyVersion"],
		}
		if _, duplicate := verifier.approved[entry.Profile]; duplicate || policies[policy.DataPolicyVersion] {
			return nil, pinport.ErrBinding
		}
		if _, err := nativePinnedValues(policy, entry.RawPin); err != nil {
			return nil, err
		}
		policies[policy.DataPolicyVersion] = true
		verifier.approved[entry.Profile] = command.PinSupportBinding{
			ProfileID: entry.Profile, DataPolicyVersion: policy.DataPolicyVersion, RetentionPolicy: policy.RetentionPolicy,
			MaskingPolicyVersion: policy.MaskingPolicyVersion, EvidenceRetention: policy.EvidenceRetention,
			DeletionPolicyVersion: policy.DeletionPolicyVersion, VersionSetJSON: entry.RawPin,
			TermsID: entry.Terms.ID, TermsSHA256: entry.Terms.SHA, Builds: builds, ReportSHA256: entry.Report,
		}
	}
	return verifier, ctx.Err()
}

func (v *approvalVerifier) verify(ctx context.Context, candidate command.PinSupportBinding) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	approved, ok := v.approved[candidate.ProfileID]
	if !ok || approved != candidate || v.seen[candidate.ProfileID] {
		return ErrSupplyTrust
	}
	v.seen[candidate.ProfileID] = true
	return nil
}

func (v *approvalVerifier) finish() error {
	if len(v.seen) != len(v.approved) {
		return ErrSupplyTrust
	}
	return nil
}
