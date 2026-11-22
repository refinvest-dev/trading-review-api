package importpinorigin_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	identity "github.com/refinvest-dev/trading-review-api/experiments/importpinidentity"
)

type artifact struct {
	sha string
	raw []byte
}

type prepared struct {
	id       int64
	profile  string
	termsID  string
	rule     string
	policy   string
	pin      string
	manifest artifact
	evidence artifact
	terms    artifact
}

type reference struct {
	ID  string `json:"snapshotID"`
	SHA string `json:"sha256"`
}

type profile struct {
	ID       string            `json:"profileID"`
	Policy   map[string]string `json:"policy"`
	Pin      string            `json:"versionSetJSON"`
	Evidence string            `json:"approvalEvidenceSha256"`
}

type manifestDocument struct {
	Version  int               `json:"schemaVersion"`
	Bindings map[string]string `json:"policyBindings"`
	Profiles []profile         `json:"profiles"`
}

type evidenceDocument struct {
	Version int               `json:"schemaVersion"`
	Profile string            `json:"profileID"`
	Rule    string            `json:"pinHashSpecificationVersion"`
	Policy  map[string]string `json:"policy"`
	Pin     string            `json:"versionSetJSON"`
	Terms   reference         `json:"termsSnapshot"`
}

var (
	errIntegrity = errors.New("synthetic stored metadata integrity failure")
	errBinding   = errors.New("synthetic binding mismatch")
	errBudget    = errors.New("synthetic artifact budget exceeded")
	errConflict  = errors.New("synthetic request mismatch")
	errBlocked   = errors.New("synthetic scope blocked")
	errUnready   = errors.New("synthetic prepared input unavailable")
	errRetry     = errors.New("synthetic artifact adoption requires a new DB attempt")
)

func sha(raw []byte) string {
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:])
}

func fixturePrepared(t *testing.T, id int64) prepared {
	t.Helper()
	read := func(name string) artifact {
		raw, err := os.ReadFile("../../scripts/testdata/import-pin-supply/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		return artifact{sha: sha(raw), raw: raw}
	}
	p := prepared{id: id, manifest: read("manifest"), evidence: read("evidence"), terms: read("terms")}
	var manifest manifestDocument
	var evidence evidenceDocument
	if err := json.Unmarshal(p.manifest.raw, &manifest); err != nil || len(manifest.Profiles) != 1 {
		t.Fatal("unexpected synthetic manifest")
	}
	if err := json.Unmarshal(p.evidence.raw, &evidence); err != nil {
		t.Fatal(err)
	}
	policy, err := json.Marshal(manifest.Profiles[0].Policy)
	if err != nil {
		t.Fatal(err)
	}
	p.profile, p.pin, p.policy = manifest.Profiles[0].ID, manifest.Profiles[0].Pin, string(policy)
	p.rule, p.termsID = evidence.Rule, evidence.Terms.ID
	if err := validatePrepared(p); err != nil {
		t.Fatal(err)
	}
	return p
}

func validArtifact(a artifact, limit int) error {
	if len(a.raw) == 0 || len(a.raw) > limit {
		return errBudget
	}
	if sha(a.raw) != a.sha {
		return errIntegrity
	}
	return nil
}

// These are cross-reference checks for one known synthetic profile, not the
// production V1 Schema loader, trusted release validation or Compute approval.
func validateMetadata(p prepared) error {
	if err := validArtifact(p.manifest, 262144); err != nil {
		return err
	}
	if err := validArtifact(p.evidence, 65536); err != nil {
		return err
	}

	var manifest manifestDocument
	var evidence evidenceDocument
	var policy map[string]string
	if json.Unmarshal(p.manifest.raw, &manifest) != nil || json.Unmarshal(p.evidence.raw, &evidence) != nil ||
		json.Unmarshal([]byte(p.policy), &policy) != nil || len(manifest.Profiles) != 1 {
		return errBinding
	}

	selected := manifest.Profiles[0]
	if manifest.Version != 1 || evidence.Version != 1 ||
		selected.ID != p.profile || evidence.Profile != p.profile ||
		manifest.Bindings[policy["dataPolicyVersion"]] != p.profile ||
		!reflect.DeepEqual(policy, selected.Policy) || !reflect.DeepEqual(policy, evidence.Policy) ||
		p.pin != selected.Pin || p.pin != evidence.Pin ||
		selected.Evidence != p.evidence.sha || evidence.Rule != p.rule || p.rule != identity.Specification ||
		evidence.Terms.ID != p.termsID || evidence.Terms.SHA != p.terms.sha {
		return errBinding
	}

	if _, err := identity.Verify(p.pin); err != nil {
		return errIntegrity
	}
	return nil
}

func validatePrepared(p prepared) error {
	if err := validateMetadata(p); err != nil {
		return err
	}
	if err := validArtifact(p.terms, 262144); err != nil {
		return err
	}

	var terms struct {
		Version     int    `json:"schemaVersion"`
		ID          string `json:"snapshotID"`
		Instruments []struct {
			ID      string `json:"instrumentId"`
			Version string `json:"instrumentTermsVersion"`
		} `json:"instruments"`
	}
	var pin struct {
		Reconstruction struct {
			Terms map[string]string `json:"instrumentTermsVersionByInstrument"`
		} `json:"reconstruction"`
	}
	if json.Unmarshal(p.terms.raw, &terms) != nil || json.Unmarshal([]byte(p.pin), &pin) != nil ||
		terms.Version != 1 || terms.ID != p.termsID {
		return errBinding
	}

	versions := map[string]string{}
	for _, item := range terms.Instruments {
		if _, duplicate := versions[item.ID]; duplicate {
			return errBinding
		}
		versions[item.ID] = item.Version
	}
	if !reflect.DeepEqual(versions, pin.Reconstruction.Terms) {
		return errBinding
	}
	return nil
}
