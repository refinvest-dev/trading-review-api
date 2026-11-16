package ownerquery

// ListAccountsQuery is an in-process request supplied by a verified identity path.
// OwnerID alone is not authentication. Defaults belong to a future inbound adapter.
type ListAccountsQuery struct {
	OwnerID string
	Page    int64
	Size    int32
}

type AccountPage struct {
	Items []Account
	Page  int64
	Size  int32
	Total int64
}
