package importpins

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
)

type supplyLoader struct {
	open      OpenSupplyArtifact
	available map[string]bool
	raw       map[string]string
	total     int
	schemas   supplySchemas
}

type supplyTermsRef struct {
	ID  string `json:"snapshotID"`
	SHA string `json:"sha256"`
}

type supplyRelease struct {
	Version  int    `json:"schemaVersion"`
	ID       string `json:"releaseID"`
	Manifest string `json:"manifestSha256"`
	Profiles []struct {
		ID       string         `json:"profileID"`
		Evidence string         `json:"approvalEvidenceSha256"`
		Terms    supplyTermsRef `json:"termsSnapshot"`
	} `json:"profiles"`
}

type supplyProfileRef struct {
	evidence string
	terms    supplyTermsRef
}

func (l *supplyLoader) read(ctx context.Context, digest string, limit int) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !l.available[digest] {
		return "", pinport.ErrBinding
	}
	if raw, ok := l.raw[digest]; ok {
		if len(raw) > limit {
			return "", pinport.ErrBudget
		}
		return raw, nil
	}
	remaining := maxSupplyBytes - l.total
	if remaining < limit {
		limit = remaining
	}
	if limit <= 0 {
		return "", pinport.ErrBudget
	}

	reader, err := l.open(ctx, digest)
	if err != nil {
		// Even a faulty opener returning both reader and error must not leak it.
		if reader != nil {
			_ = reader.Close()
		}
		if cause := ctx.Err(); cause != nil {
			return "", cause
		}
		return "", ErrSupplyIO
	}
	if reader == nil {
		return "", ErrSupplyIO
	}
	bytes, readErr := io.ReadAll(io.LimitReader(supplyContextReader{ctx, reader}, int64(limit)+1))
	closeErr := reader.Close()
	if cause := ctx.Err(); cause != nil {
		return "", cause
	}
	if readErr != nil || closeErr != nil {
		return "", ErrSupplyIO
	}
	if len(bytes) > limit {
		return "", pinport.ErrBudget
	}
	if supplySHA(bytes) != digest {
		return "", pinport.ErrIdentity
	}

	owned := string(bytes)
	l.raw[digest] = owned
	l.total += len(bytes)
	return owned, nil
}

type supplyContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r supplyContextReader) Read(bytes []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(bytes)
}

func (l *supplyLoader) bind(ctx context.Context, trust SupplyTrust) (*Provider, []command.PinSupportBinding, error) {
	releaseRaw, err := l.read(ctx, trust.ReleaseSHA256, maxReleaseBytes)
	if err != nil {
		return nil, nil, err
	}
	var release supplyRelease
	if err := l.schemas.decode(ctx, "release", releaseRaw, &release); err != nil {
		return nil, nil, err
	}
	manifestRaw, err := l.read(ctx, release.Manifest, pinport.MaxManifestBytes)
	if err != nil {
		return nil, nil, err
	}
	var manifest bindingManifest
	if err := l.schemas.decode(ctx, "manifest", manifestRaw, &manifest); err != nil {
		return nil, nil, err
	}
	refs, err := releaseBindings(release, manifest)
	if err != nil {
		return nil, nil, err
	}

	provider := &Provider{defaultProfile: manifest.Default, bindings: manifest.Bindings, prepared: map[string]pinport.PreparedSelection{}}
	evidenceIDs, termsIDs := map[string]string{}, map[string]string{}
	descriptors := map[supplyTermIdentity]any{}
	archivePool := map[string]pinport.Artifact{}
	reports := make([]command.PinSupportBinding, 0, len(manifest.Profiles))
	for _, profile := range manifest.Profiles {
		ref := refs[profile.ID]
		evidenceRaw, err := l.read(ctx, ref.evidence, pinport.MaxEvidenceBytes)
		if err != nil {
			return nil, nil, err
		}
		var evidence bindingEvidence
		if err := l.schemas.decode(ctx, "evidence", evidenceRaw, &evidence); err != nil {
			return nil, nil, err
		}
		termsRef := supplyTermsRef{evidence.Terms.ID, evidence.Terms.SHA}
		if ref.terms != termsRef || !registerSupplyID(evidenceIDs, evidence.ID, ref.evidence) || !registerSupplyID(termsIDs, termsRef.ID, termsRef.SHA) {
			return nil, nil, pinport.ErrBinding
		}
		builds := command.PinBuildBindings{ProducerSHA256: evidence.Builds.Producer, ReaderSHA256: evidence.Builds.Reader, ComputeSHA256: evidence.Builds.Compute}
		if builds != trust.Builds {
			return nil, nil, ErrSupplyTrust
		}
		termsRaw, err := l.read(ctx, termsRef.SHA, pinport.MaxTermsBytes)
		if err != nil {
			return nil, nil, err
		}
		var terms bindingTerms
		if err := l.schemas.decode(ctx, "terms", termsRaw, &terms); err != nil {
			return nil, nil, err
		}
		if err := validateSupplyTerms(terms, descriptors); err != nil {
			return nil, nil, err
		}

		policy := importing.Policy{
			DataPolicyVersion: profile.Policy["dataPolicyVersion"], RetentionPolicy: profile.Policy["retentionPolicy"],
			MaskingPolicyVersion: profile.Policy["maskingPolicyVersion"], EvidenceRetention: profile.Policy["evidenceRetention"],
			DeletionPolicyVersion: profile.Policy["deletionPolicyVersion"],
		}
		pins, err := nativePinnedValues(policy, profile.RawPin)
		if err != nil {
			return nil, nil, err
		}
		archives, err := pinport.NewArchiveInputs([]byte(manifestRaw), []byte(evidenceRaw), []byte(termsRaw))
		if err != nil {
			return nil, nil, err
		}
		// Retain one immutable string per SHA across prepared profiles.
		for _, artifact := range []*pinport.Artifact{&archives.Manifest, &archives.Evidence, &archives.Terms} {
			if shared, ok := archivePool[artifact.SHA256()]; ok {
				*artifact = shared
			} else {
				archivePool[artifact.SHA256()] = *artifact
			}
		}
		origin := pinport.NativeOrigin{HashRule: evidence.Rule, ManifestSHA256: release.Manifest, ProfileID: profile.ID,
			EvidenceSHA256: ref.evidence, TermsID: termsRef.ID, TermsSHA256: termsRef.SHA}
		prepared, err := BindNative(pins, origin, archives)
		if err != nil {
			return nil, nil, err
		}
		provider.prepared[profile.ID] = prepared
		reports = append(reports, command.PinSupportBinding{
			ProfileID: profile.ID, DataPolicyVersion: policy.DataPolicyVersion, RetentionPolicy: policy.RetentionPolicy,
			MaskingPolicyVersion: policy.MaskingPolicyVersion, EvidenceRetention: policy.EvidenceRetention,
			DeletionPolicyVersion: policy.DeletionPolicyVersion, VersionSetJSON: profile.RawPin,
			TermsID: termsRef.ID, TermsSHA256: termsRef.SHA, Builds: builds, ReportSHA256: evidence.Report,
		})
	}
	return provider, reports, nil
}

func releaseBindings(release supplyRelease, manifest bindingManifest) (map[string]supplyProfileRef, error) {
	refs := map[string]supplyProfileRef{}
	for _, profile := range release.Profiles {
		if _, duplicate := refs[profile.ID]; duplicate {
			return nil, pinport.ErrBinding
		}
		refs[profile.ID] = supplyProfileRef{profile.Evidence, profile.Terms}
	}
	if len(refs) != len(manifest.Profiles) || len(manifest.Bindings) != len(manifest.Profiles) {
		return nil, pinport.ErrBinding
	}
	seen := map[string]bool{}
	for _, profile := range manifest.Profiles {
		if seen[profile.ID] || refs[profile.ID].evidence != profile.Evidence || manifest.Bindings[profile.Policy["dataPolicyVersion"]] != profile.ID {
			return nil, pinport.ErrBinding
		}
		seen[profile.ID] = true
	}
	if !seen[manifest.Default] {
		return nil, pinport.ErrBinding
	}
	for policy, profile := range manifest.Bindings {
		if !immutableSupplyText(policy, 100, true) || !seen[profile] {
			return nil, pinport.ErrBinding
		}
	}
	return refs, nil
}

func registerSupplyID(ids map[string]string, id, digest string) bool {
	previous, exists := ids[id]
	if exists {
		return previous == digest
	}
	ids[id] = digest
	return true
}

func supplyDigest(value string) bool {
	return len(value) == 64 && strings.Trim(value, "0123456789abcdef") == ""
}

func supplySHA(bytes []byte) string { hash := sha256.Sum256(bytes); return hex.EncodeToString(hash[:]) }
