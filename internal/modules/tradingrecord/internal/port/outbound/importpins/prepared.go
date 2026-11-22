package importpins

import (
	"crypto/sha256"
	"encoding/hex"
)

// PreparedSelection keeps immutable selected inputs. Its construction verifies
// value/digest links only; metadata interpretation and trusted approval are separate.
type PreparedSelection struct {
	pins     PinnedValues
	origin   NativeOrigin
	archives ArchiveInputs
}

// Artifact owns exact bytes as an immutable string, including whitespace/newlines.
type Artifact struct {
	raw    string
	digest string
}

type ArchiveInputs struct {
	Manifest Artifact
	Evidence Artifact
	Terms    Artifact
}

const (
	MaxManifestBytes = 262144
	MaxEvidenceBytes = 65536
	MaxTermsBytes    = 262144
)

func NewArchiveInputs(manifest, evidence, terms []byte) (ArchiveInputs, error) {
	inputs := [][]byte{manifest, evidence, terms}
	limits := []int{MaxManifestBytes, MaxEvidenceBytes, MaxTermsBytes}
	for i, raw := range inputs {
		if len(raw) == 0 {
			return ArchiveInputs{}, ErrInvalidValues
		}
		if len(raw) > limits[i] {
			return ArchiveInputs{}, ErrBudget
		}
	}
	return ArchiveInputs{
		Manifest: copyArtifact(manifest),
		Evidence: copyArtifact(evidence),
		Terms:    copyArtifact(terms),
	}, nil
}

func NewPreparedSelection(
	pins PinnedValues,
	origin NativeOrigin,
	archives ArchiveInputs,
) (PreparedSelection, error) {
	if !pins.valid() {
		return PreparedSelection{}, ErrInvalidValues
	}
	if pins.versions.Analytics != nil || len(pins.versions.Reconstruction.InstrumentTermsVersionByInstrument) == 0 {
		return PreparedSelection{}, ErrUnsupportedProfile
	}
	if err := origin.Validate(); err != nil {
		return PreparedSelection{}, err
	}
	for _, role := range []struct {
		artifact Artifact
		digest   string
		limit    int
	}{
		{archives.Manifest, origin.ManifestSHA256, MaxManifestBytes},
		{archives.Evidence, origin.EvidenceSHA256, MaxEvidenceBytes},
		{archives.Terms, origin.TermsSHA256, MaxTermsBytes},
	} {
		if len(role.artifact.raw) > role.limit {
			return PreparedSelection{}, ErrBudget
		}
		if len(role.artifact.raw) == 0 || !validSHA(role.artifact.digest) {
			return PreparedSelection{}, ErrInvalidValues
		}
		if role.artifact.digest != role.digest {
			return PreparedSelection{}, ErrBinding
		}
	}
	return PreparedSelection{pins: pins, origin: origin, archives: archives}, nil
}

func (p PreparedSelection) Pins() PinnedValues { return p.pins }

func (p PreparedSelection) Origin() NativeOrigin { return p.origin }

func (p PreparedSelection) Archives() ArchiveInputs { return p.archives }

func (a Artifact) Raw() string { return a.raw }

func (a Artifact) SHA256() string { return a.digest }

func (a Artifact) Size() int { return len(a.raw) }

func copyArtifact(raw []byte) Artifact {
	owned := string(raw)
	hash := sha256.Sum256([]byte(owned))
	return Artifact{raw: owned, digest: hex.EncodeToString(hash[:])}
}
