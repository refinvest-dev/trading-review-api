package normalizationrun

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/rawartifact"
)

// StoredRun is the immutable input of one Run as the database returns it. jsonb does not keep key order.
type StoredRun struct {
	BookID, SessionID                            int64
	InputFingerprint                             string
	InputJSON, IdentityJSON, InstrumentTermsJSON string
}

// VerifySubmission checks that the stored input still hashes to its fingerprint and that the pinned artifacts and
// instrument terms agree with that identity. It returns the trade and position descriptors in that order.
func VerifySubmission(run StoredRun) ([]ArtifactInput, error) {
	var identity map[string]any
	if json.Unmarshal([]byte(run.IdentityJSON), &identity) != nil {
		return nil, ErrInvalidValue
	}
	text, err := canonical(identity)
	if err != nil {
		return nil, ErrInvalidValue
	}
	digest := sha256.Sum256(text)
	if hex.EncodeToString(digest[:]) != run.InputFingerprint {
		return nil, ErrInvalidValue
	}

	var view struct {
		TradingBookID          string   `json:"tradingBookId"`
		SourceImportSessionIDs []string `json:"sourceImportSessionIds"`
		ArtifactsByRole        map[string]struct {
			ArtifactID string `json:"artifactId"`
			SHA256     string `json:"sha256"`
		} `json:"artifactsByRole"`
		TargetVersionSet struct {
			Reconstruction struct {
				Terms map[string]string `json:"instrumentTermsVersionByInstrument"`
			} `json:"reconstruction"`
		} `json:"targetVersionSet"`
	}
	if json.Unmarshal(text, &view) != nil || view.TradingBookID != strconv.FormatInt(run.BookID, 10) ||
		len(view.SourceImportSessionIDs) != 1 || view.SourceImportSessionIDs[0] != strconv.FormatInt(run.SessionID, 10) {
		return nil, ErrInvalidValue
	}

	var input struct {
		Artifacts []struct {
			ArtifactID    int64  `json:"artifactId"`
			Role          string `json:"role"`
			SHA256        string `json:"sha256"`
			ContentLength int64  `json:"contentLength"`
			MediaType     string `json:"mediaType"`
			Dialect       string `json:"dialect"`
		} `json:"artifacts"`
	}
	if json.Unmarshal([]byte(run.InputJSON), &input) != nil || len(input.Artifacts) != 2 || len(view.ArtifactsByRole) != 2 {
		return nil, ErrInvalidValue
	}
	pinned := make(map[string]ArtifactInput, 2)
	for _, a := range input.Artifacts {
		descriptor := ArtifactInput{ID: a.ArtifactID, Role: a.Role, SHA256: a.SHA256, ContentLength: a.ContentLength,
			MediaType: a.MediaType, Dialect: a.Dialect}
		declared, ok := view.ArtifactsByRole[a.Role]
		if !ok || !validDescriptor(descriptor, a.Role) || declared.ArtifactID != strconv.FormatInt(a.ArtifactID, 10) ||
			declared.SHA256 != a.SHA256 {
			return nil, ErrInvalidValue
		}
		pinned[a.Role] = descriptor
	}
	trade, hasTrade := pinned[rawartifact.TradeHistoryRole]
	position, hasPosition := pinned[rawartifact.PositionHistoryRole]
	if !hasTrade || !hasPosition {
		return nil, ErrInvalidValue
	}

	var terms []struct {
		InstrumentID string `json:"instrumentId"`
		Version      string `json:"instrumentTermsVersion"`
	}
	versions := view.TargetVersionSet.Reconstruction.Terms
	if json.Unmarshal([]byte(run.InstrumentTermsJSON), &terms) != nil || len(terms) == 0 {
		return nil, ErrInvalidValue
	}
	for _, term := range terms {
		if term.Version == "" || versions[term.InstrumentID] != term.Version {
			return nil, ErrInvalidValue
		}
	}

	return []ArtifactInput{trade, position}, nil
}
