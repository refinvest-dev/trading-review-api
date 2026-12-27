package transactions_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// Experimental contracts must not silently become production dependencies.
func TestExperimentsStayIsolated(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("test source location unavailable")
	}

	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../.."))
	// Local agent tools check out other branches of this repository here.
	worktrees := filepath.Join(root, ".claude", "worktrees")
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "vendor" || path == worktrees {
				return filepath.SkipDir
			}

			return nil
		}

		if !strings.HasSuffix(path, ".go") {
			return nil
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}

		if strings.HasPrefix(filepath.ToSlash(rel), "experiments/") {
			return nil
		}

		parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}

		for _, spec := range parsed.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}

			if strings.HasPrefix(importPath, "github.com/refinvest-dev/trading-review-api/experiments/") {
				t.Errorf("%s imports experimental package %s", rel, importPath)
			}
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
