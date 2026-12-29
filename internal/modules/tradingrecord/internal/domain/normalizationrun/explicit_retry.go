package normalizationrun

import "errors"

// ErrInputChanged means an explicit retry would not calculate the input of the Run it follows.
var ErrInputChanged = errors.New("normalization retry input differs from the previous run")

// PreviousRun is the stored failed Run that an explicit retry follows. It is read and never changed.
type PreviousRun struct {
	ID string
	StoredRun
	LogicalKey                              string
	TargetVersionSetJSON, DataPolicyVersion string
	Generation                              int64
	ResultPin                               ResultPin
}

// NewRetryAdmission pins a new Run to the input, terms and result pair of the previous one. The caller supplies the
// rebuilt input, the two current policies and new identifiers; the result pair of in is not used.
// ErrInvalidValue means that a stored value cannot be restored, ErrInputChanged that it is another input.
func NewRetryAdmission(in AdmissionInput, previous PreviousRun) (Admission, error) {
	if err := previous.verify(in.Owner); err != nil {
		return Admission{}, err
	}

	in.ResultPin = previous.ResultPin
	in.RetryOfRunID = previous.ID
	admission, err := NewAdmission(in)
	if err != nil {
		return Admission{}, err
	}

	// The logical key covers the owner, the input identity, the deletion generation and the result pair.
	if admission.LogicalKey != previous.LogicalKey || admission.DataPolicyVersion != previous.DataPolicyVersion {
		return Admission{}, ErrInputChanged
	}
	for _, text := range [][2]string{
		{admission.InputIdentityJSON, previous.IdentityJSON},
		{admission.InputJSON, previous.InputJSON},
		{admission.TargetVersionSetJSON, previous.TargetVersionSetJSON},
		{admission.InstrumentTermsJSON, previous.InstrumentTermsJSON},
	} {
		same, err := sameText(text[0], text[1])
		if err != nil {
			return Admission{}, err
		}
		if !same {
			return Admission{}, ErrInputChanged
		}
	}
	return admission, nil
}

// verify checks that the stored Run agrees with itself, so a damaged row is not reported as a changed input.
func (r PreviousRun) verify(owner int64) error {
	if !validUUID(r.ID) {
		return ErrInvalidValue
	}
	if _, err := VerifySubmission(r.StoredRun); err != nil {
		return err
	}
	logical, err := LogicalKey(owner, r.InputFingerprint, r.Generation, r.ResultPin)
	if err != nil {
		return err
	}
	if logical != r.LogicalKey {
		return ErrInvalidValue
	}
	return nil
}

// sameText compares two JSON texts by value, because jsonb does not keep the order of keys.
func sameText(left, right string) (bool, error) {
	first, err := CanonicalText(left)
	if err != nil {
		return false, err
	}
	second, err := CanonicalText(right)
	if err != nil {
		return false, err
	}
	return first == second, nil
}
