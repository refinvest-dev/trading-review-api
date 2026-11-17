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

func TestProductionRecordInternalRejectsForeignImporter(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("source location unavailable")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	command := exec.CommandContext(ctx, "go", "list", "./testdata/forbidden/analysis")
	command.Dir = filepath.Dir(file)
	output, err := command.CombinedOutput()
	if err == nil ||
		!strings.Contains(string(output), "use of internal package") ||
		!strings.Contains(string(output), "not allowed") {
		t.Fatalf("expected production nested internal rejection: %v: %s", err, output)
	}
}
