package importpins

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"

	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
)

// installationDirectory is private to this concrete file adapter. It permits
// testing read/Close failures without broadening the business Port surface.
type installationDirectory interface {
	Names(int) ([]string, error)
	OpenRegular(context.Context, string) (io.ReadCloser, error)
	Close() error
}

type localDirectory struct{ file *os.File }

func (d *localDirectory) Names(limit int) ([]string, error) { return d.file.Readdirnames(limit) }
func (d *localDirectory) Close() error                      { return d.file.Close() }

func localComponent(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\\x00:")
}

func absoluteLocalPath(path string) bool {
	return path != "" && filepath.IsAbs(path) && path == filepath.Clean(path) && !strings.ContainsRune(path, 0)
}

func outsideArtifactRoot(root, approval string) bool {
	if !absoluteLocalPath(root) || !absoluteLocalPath(approval) {
		return false
	}
	relative, err := filepath.Rel(root, approval)
	// Different volumes are also separate roots. Native open still rejects UNC
	// and non-local device paths; a lexical distinction does not prove ACLs.
	return err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func readInstallation(ctx context.Context, reader io.ReadCloser, limit int) (string, error) {
	raw, readErr := io.ReadAll(io.LimitReader(supplyContextReader{ctx, reader}, int64(limit)+1))
	closeErr := reader.Close()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if readErr != nil || closeErr != nil {
		return "", ErrSupplyIO
	}
	if len(raw) > limit {
		return "", pinport.ErrBudget
	}
	return string(raw), nil
}
