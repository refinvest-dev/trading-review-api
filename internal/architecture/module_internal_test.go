package architecture_test

import (
	"context"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestNestedInternalPackagesRejectForeignImporters(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("source location unavailable")
	}

	for _, tc := range []struct{ name, directory string }{
		{"another module to record internal", "./testdata/forbidden/analysis"},
		{"same module to feature internal", "../modules/tradingrecord/testdata/forbidden/sibling"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			command := exec.CommandContext(ctx, "go", "list", tc.directory)
			command.Dir = filepath.Dir(file)
			output, err := command.CombinedOutput()
			if err == nil ||
				!strings.Contains(string(output), "use of internal package") ||
				!strings.Contains(string(output), "not allowed") {
				t.Fatalf("expected production nested internal rejection: %v: %s", err, output)
			}
		})
	}
}
