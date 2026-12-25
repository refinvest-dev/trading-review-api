package domain

// PublishedResult is what the public form of a COMPLETED Run names of the result published with it.
type PublishedResult struct {
	ID           int64
	ResultHash   string
	EvidenceHash string
}

// Validate checks a stored identity. It does not check the hashes against the result.
func (r PublishedResult) Validate() error {
	if r.ID <= 0 || !IsSHA256(r.ResultHash) || !IsSHA256(r.EvidenceHash) {
		return ErrInvalidRun
	}

	return nil
}
