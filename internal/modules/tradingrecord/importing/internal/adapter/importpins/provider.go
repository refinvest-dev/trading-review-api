package importpins

import (
	"context"
	"errors"
	"io"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
)

// Provider publishes one fully checked, immutable release. It owns no live I/O.
type Provider struct {
	defaultProfile string
	bindings       map[string]string
	prepared       map[string]pinport.PreparedSelection
}

// SupplyTrust is supplied independently of the release bytes by trusted composition.
// VerifySupport must verify the exact independent tuple against an executed report;
// checking membership in a list copied from the release does not establish trust.
type SupplyTrust struct {
	ReleaseSHA256 string
	Builds        command.PinBuildBindings
	VerifySupport func(context.Context, command.PinSupportBinding) error
}

// OpenSupplyArtifact accepts only inventory SHA keys. Implementations must honor
// ctx during Open AND Read and return a reader whose Close releases the resource.
// This loader does not turn arbitrary blocking readers into cancellable I/O.
type OpenSupplyArtifact func(context.Context, string) (io.ReadCloser, error)

var (
	ErrSupplySchema = errors.New("invalid import pin supply schema")
	ErrSupplyTrust  = errors.New("import pin supply trust verification failed")
	ErrSupplyIO     = errors.New("import pin supply I/O failed")
)

const (
	maxReleaseBytes    = 32768
	maxSupplyArtifacts = 34
	maxSupplyBytes     = 2097152
)

// LoadProvider requires a finite caller deadline. It checks every profile and
// closes each bounded stream before publishing; failure returns no provider.
func LoadProvider(ctx context.Context, inventory []string, open OpenSupplyArtifact, trust SupplyTrust) (*Provider, error) {
	if ctx == nil || open == nil || trust.VerifySupport == nil {
		return nil, ErrSupplyTrust
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, bounded := ctx.Deadline(); !bounded {
		return nil, ErrSupplyTrust
	}
	if len(inventory) == 0 || len(inventory) > maxSupplyArtifacts {
		return nil, pinport.ErrBudget
	}
	if !supplyDigest(trust.ReleaseSHA256) || !supplyDigest(trust.Builds.ProducerSHA256) ||
		!supplyDigest(trust.Builds.ReaderSHA256) || !supplyDigest(trust.Builds.ComputeSHA256) {
		return nil, ErrSupplyTrust
	}

	available := make(map[string]bool, len(inventory))
	for _, digest := range inventory {
		if !supplyDigest(digest) || available[digest] {
			return nil, pinport.ErrBinding
		}
		available[digest] = true
	}
	if !available[trust.ReleaseSHA256] {
		return nil, ErrSupplyTrust
	}

	schemas, err := compileSupplySchemas()
	if err != nil {
		return nil, err
	}
	loader := supplyLoader{open: open, available: available, raw: map[string]string{}, schemas: schemas}
	provider, reports, err := loader.bind(ctx, trust)
	if err != nil {
		return nil, err
	}
	if len(loader.raw) != len(available) {
		return nil, pinport.ErrBinding
	}

	for _, report := range reports {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		err := trust.VerifySupport(ctx, report)
		if cause := ctx.Err(); cause != nil {
			return nil, cause
		}
		if err != nil {
			return nil, ErrSupplyTrust
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return provider, nil
}

// Resolve performs no file/network/DB access. Primitive strings share immutable
// owned artifact data; the whole release is not copied per request.
func (p *Provider) Resolve(ctx context.Context, policy *string) (command.PinProfile, error) {
	if p == nil || ctx == nil {
		return command.PinProfile{}, command.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return command.PinProfile{}, err
	}
	profile := p.defaultProfile
	if policy != nil {
		requested := *policy
		profile = p.bindings[requested]
		if profile == "" {
			return command.PinProfile{}, command.ErrVersionUnavailable
		}
	}
	prepared, ok := p.prepared[profile]
	if !ok {
		return command.PinProfile{}, command.ErrUnavailable
	}
	pins, origin, archives := prepared.Pins(), prepared.Origin(), prepared.Archives()
	selected := pins.Policy()
	return command.PinProfile{
		DataPolicyVersion: selected.DataPolicyVersion, RetentionPolicy: selected.RetentionPolicy,
		MaskingPolicyVersion: selected.MaskingPolicyVersion, EvidenceRetention: selected.EvidenceRetention,
		DeletionPolicyVersion: selected.DeletionPolicyVersion, VersionSetJSON: pins.VersionsJSON(),
		Origin: command.PinOrigin{HashRule: origin.HashRule, ManifestSHA256: origin.ManifestSHA256,
			ProfileID: origin.ProfileID, EvidenceSHA256: origin.EvidenceSHA256, TermsID: origin.TermsID, TermsSHA256: origin.TermsSHA256},
		ManifestJSON: archives.Manifest.Raw(), ApprovalEvidenceJSON: archives.Evidence.Raw(), TermsSnapshotJSON: archives.Terms.Raw(),
	}, nil
}

// SupportsProfile asks the same question for a profile value: the policy, origin references and version
// document must equal the release's own selection. The archive bodies are not part of the question.
func (p *Provider) SupportsProfile(profile command.PinProfile) bool {
	return p.Supports(
		pinport.NativeOrigin{
			HashRule: profile.Origin.HashRule, ManifestSHA256: profile.Origin.ManifestSHA256, ProfileID: profile.Origin.ProfileID,
			EvidenceSHA256: profile.Origin.EvidenceSHA256, TermsID: profile.Origin.TermsID, TermsSHA256: profile.Origin.TermsSHA256,
		},
		importing.Policy{
			DataPolicyVersion: profile.DataPolicyVersion, RetentionPolicy: profile.RetentionPolicy,
			MaskingPolicyVersion: profile.MaskingPolicyVersion, EvidenceRetention: profile.EvidenceRetention,
			DeletionPolicyVersion: profile.DeletionPolicyVersion,
		},
		profile.VersionSetJSON)
}

// Supports reports whether this release holds exactly the stored pin: the same profile, origin references
// (manifest, approval evidence and terms digests), policy and version document. It answers from the
// release already loaded and never substitutes a nearby or current profile.
func (p *Provider) Supports(origin pinport.NativeOrigin, policy importing.Policy, versionsJSON string) bool {
	if p == nil || versionsJSON == "" {
		return false
	}
	prepared, ok := p.prepared[origin.ProfileID]
	if !ok {
		return false
	}
	pins := prepared.Pins()
	return prepared.Origin() == origin && pins.Policy() == policy && pins.VersionsJSON() == versionsJSON
}
