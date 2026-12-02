package owneradmission

// ImportSessionListQuery carries normalized input. The admission gate supplies the owner.
type ImportSessionListQuery struct {
	BookID string
	Page   int64
	Size   int32
}
