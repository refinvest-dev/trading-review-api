package modulebound_test

import (
	"context"
	"go/parser"
	"go/token"
	"io/fs"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func sourceRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("source location unavailable")
	}

	return filepath.Dir(file)
}

func TestNestedInternalRejectsForeignModuleImport(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "go", "list", "./testdata/forbidden/analysis")
	cmd.Dir = sourceRoot(t)
	output, err := cmd.CombinedOutput()
	if err == nil ||
		!strings.Contains(string(output), "use of internal package") ||
		!strings.Contains(string(output), "not allowed") {
		t.Fatalf("expected Go compiler boundary rejection, got %v: %s", err, output)
	}
}

func TestWorkflowAndBusinessContractsDoNotImportInfrastructure(t *testing.T) {
	root := sourceRoot(t)
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}

		rel, _ := filepath.Rel(root, path)
		normalized := filepath.ToSlash(rel)
		checked := strings.Contains(normalized, "/contract/") || strings.Contains(normalized, "/application/") || strings.Contains(normalized, "/port/")
		if !checked {
			return nil
		}

		parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}

		for _, spec := range parsed.Imports {
			name, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}

			isRoot := strings.HasSuffix(name, "/modules/tradingrecord") || strings.HasSuffix(name, "/modules/analysis")
			if strings.Contains(name, "jackc/pgx") ||
				strings.Contains(name, "/txscope") ||
				strings.Contains(name, "/adapter/") ||
				isRoot {
				t.Errorf("business boundary %s imports %s", rel, name)
			}
			if strings.Contains(normalized, "/contract/") && strings.HasPrefix(name, "github.com/") {
				t.Errorf("fixture public contract imports external package %s", name)
			}
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
