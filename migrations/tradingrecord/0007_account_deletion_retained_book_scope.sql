-- Published Record scope for Analysis verification after live Book removal.
CREATE VIEW trading_account_deletion_retained_book_scope AS
SELECT request_id, book_id FROM trading_account_deletion_books;
