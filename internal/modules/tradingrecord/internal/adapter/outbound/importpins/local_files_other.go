//go:build !linux && !windows

package importpins

import (
	"context"
	"io"
)

// Unsupported platforms fail closed instead of falling back to a path Open.
func openInstallationDirectory(context.Context, string) (installationDirectory, error) {
	return nil, ErrSupplyIO
}
func (d *localDirectory) OpenRegular(context.Context, string) (io.ReadCloser, error) {
	return nil, ErrSupplyIO
}
