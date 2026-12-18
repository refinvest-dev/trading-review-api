package normalization

import "testing"

// Core derives the same key from the same four values, so a delivery can change hands without a second request.
func TestAcknowledgementKeyMatchesCore(t *testing.T) {
	const want = "5fba17cd36033ab9930d76bc90b3a908eb9f28ebacc0207fe20841f8c6a2c2df"
	if got := AcknowledgementKey("00000000-0000-4000-8000-000000000001", "job-1", "payload-1", Persisted); got != want {
		t.Fatal(got)
	}
}
