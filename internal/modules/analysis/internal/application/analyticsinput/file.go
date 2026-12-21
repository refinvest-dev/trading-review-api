package analyticsinput

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash"
	"io"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/analyticsinput"
	domain "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain/analyticsinput"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

// file counts and hashes exactly the bytes its writer accepted and keeps the first write failure.
type file struct {
	target io.Writer
	digest hash.Hash
	size   int64
	err    error
}

func newFile(target io.Writer) *file { return &file{target: target, digest: sha256.New()} }

func (f *file) write(data []byte) {
	if f.err != nil {
		return
	}

	n, err := f.target.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	if err != nil {
		f.err = err
		return
	}

	f.digest.Write(data)
	f.size += int64(n)
}

func (f *file) text(literal string) { f.write([]byte(literal)) }

// value writes the canonical form. A stored value the form cannot hold means the Revision is damaged.
func (f *file) value(value any) error {
	raw, err := canonicaljson.Marshal(value)
	if err != nil {
		return errors.Join(contract.ErrIntegrity, err)
	}
	f.write(raw)

	return nil
}

func (f *file) content(reference string) domain.ArtifactContent {
	return domain.ArtifactContent{
		CoreReferenceID: reference, ByteSize: f.size, SHA256: hex.EncodeToString(f.digest.Sum(nil)),
	}
}
