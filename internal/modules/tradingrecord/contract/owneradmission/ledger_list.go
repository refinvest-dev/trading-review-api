package owneradmission

// LedgerRevisionListQuery carries normalized input. The admission gate supplies the owner.
type LedgerRevisionListQuery struct {
	BookID string
	Page   int64
	Size   int32
}
