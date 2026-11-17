package ownerquery

// ListBooksQuery is an in-process metadata request, not authentication or an HTTP DTO.
type ListBooksQuery struct {
	OwnerID   string
	AccountID string
	Page      int64
	Size      int32
}

type BookPage struct {
	Items []Book
	Page  int64
	Size  int32
	Total int64
}
