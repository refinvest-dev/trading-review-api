package architecture_test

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

const module = "github.com/refinvest-dev/trading-review-api/"

// pureTechnology are the platform packages without I/O that business layers of any module may share.
// They may import only the standard library, which TestPureTechnologyUsesOnlyTheStandardLibrary checks.
var pureTechnology = map[string]bool{
	"internal/platform/canonicaljson": true,
	"internal/platform/ianazone":      true,
	"internal/platform/strictjson":    true,
}

func violations(path string, imports []string) []string {
	var found []string

	for _, name := range imports {
		local := strings.TrimPrefix(name, module)
		if strings.HasPrefix(name, module+"experiments/") ||
			strings.HasPrefix(name, module) && strings.Contains(local+"/", "/testsupport/") ||
			name == "testing" {
			found = append(found, "runtime imports test/experiment support")
			continue
		}
		if strings.HasPrefix(path, "cmd/") && strings.Contains(name, ".") && name != module+"internal/bootstrap" {
			found = append(found, "cmd bypasses bootstrap")
		}
		if strings.HasPrefix(path, "internal/platform/") &&
			strings.HasPrefix(name, module) &&
			!strings.HasPrefix(local, "internal/platform/") {
			found = append(found, "platform imports business/composition")
		}
		if strings.HasPrefix(path, "internal/bootstrap/") &&
			strings.Contains(local, "/modules/") &&
			strings.Contains(local, "/internal/") {
			found = append(found, "bootstrap imports nested module internal")
		}

		business := strings.Contains(path, "/domain/") || strings.Contains(path, "/application/") || strings.Contains(path, "/port/") || strings.Contains(path, "/contract/")
		if business &&
			(strings.Contains(name, "jackc/pgx") ||
				name == "database/sql" ||
				name == "net/http" ||
				(strings.HasPrefix(local, "internal/platform/") && !pureTechnology[local]) ||
				strings.Contains(local, "/adapter/")) {
			found = append(found, "business layer imports infrastructure")
		}

		found = append(found, featureViolations(path, local)...)
		if sharedValueViolation(path, name) {
			found = append(found, "shared value imports business or external code")
		}

		parts := strings.Split(path, "/")
		if len(parts) > 3 && strings.HasPrefix(path, "internal/modules/") {
			self := "internal/modules/" + parts[2] + "/"
			owner := self // the feature that owns this file, or its module
			if feature, _ := featureOf(strings.Join(parts[:len(parts)-1], "/")); feature != "" {
				owner = feature + "/"
			}

			composition := self + "internal/composition/"
			inComposition := strings.HasPrefix(path, composition)
			if len(parts) == 4 && strings.HasPrefix(local, self+"internal/") &&
				!strings.HasPrefix(local, composition) && local != strings.TrimSuffix(composition, "/") {
				found = append(found, "module root bypasses internal composition")
			}
			if strings.HasPrefix(path, self+"internal/") && name == module+strings.TrimSuffix(self, "/") {
				found = append(found, "module implementation imports its root")
			}
			if inComposition && (local == "internal/bootstrap" || strings.HasPrefix(local, "internal/bootstrap/")) {
				found = append(found, "module composition imports bootstrap")
			}
			if inComposition && strings.HasPrefix(local, "internal/modules/") &&
				!strings.HasPrefix(local, self) && !strings.Contains(local, "/contract/") {
				found = append(found, "composition imports another module implementation")
			}
			if strings.HasPrefix(path, self+"internal/") && !inComposition &&
				(local == strings.TrimSuffix(composition, "/") || strings.HasPrefix(local, composition)) {
				found = append(found, "implementation imports composition")
			}

			if strings.Contains(path, "/domain/") &&
				strings.HasPrefix(name, module) &&
				!strings.HasPrefix(local+"/", self+"internal/domain/") &&
				!strings.HasPrefix(local+"/", owner+"internal/domain/") && !pureTechnology[local] {
				found = append(found, "domain imports non-domain module code")
			}
			if strings.Contains(path, "/contract/") &&
				strings.Contains(name, ".") &&
				!strings.HasPrefix(name, module+self+"contract/") {
				found = append(found, "contract imports implementation or external SDK")
			}
			application := owner + "internal/application/"
			usesPrivateApplicationHelper := strings.HasPrefix(path, application) &&
				strings.HasPrefix(local, application+"internal/")
			if business && !usesPrivateApplicationHelper &&
				strings.HasPrefix(local, "internal/modules/") &&
				!strings.Contains(local+"/", "/domain/") &&
				!strings.Contains(local+"/", "/port/") &&
				!strings.Contains(local, "/contract/") {
				found = append(found, "business layer imports module composition or implementation")
			}
		}
		if strings.HasPrefix(path, "internal/modules/tradingrecord/") &&
			strings.HasPrefix(local, "internal/modules/analysis") {
			found = append(found, "record imports analysis")
		}
	}

	return found
}

func TestProductionDirectImportsStayWithinBoundaries(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("source location unavailable")
	}

	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../.."))
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.IsDir() {
			if entry.Name() == ".git" ||
				entry.Name() == ".claude" || // local worktrees are other checkouts
				entry.Name() == "experiments" ||
				entry.Name() == "vendor" ||
				entry.Name() == "testsupport" ||
				entry.Name() == "testdata" {
				return filepath.SkipDir
			}

			return nil
		}

		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}

		parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}

		var imports []string

		for _, spec := range parsed.Imports {
			name, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}

			imports = append(imports, name)
		}

		for _, violation := range violations(filepath.ToSlash(rel), imports) {
			t.Errorf("%s: %s", rel, violation)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestApplicationCanUseItsPrivateHelper(t *testing.T) {
	source := "internal/modules/tradingrecord/ownerread/internal/application/book/get.go"
	helper := module + "internal/modules/tradingrecord/ownerread/internal/application/internal/ownerread"

	if got := violations(source, []string{helper}); len(got) != 0 {
		t.Fatalf("private application helper rejected: %v", got)
	}
}

func TestPureTechnologyUsesOnlyTheStandardLibrary(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("source location unavailable")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../.."))

	for directory := range pureTechnology {
		sources, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(directory), "*.go"))
		if err != nil || len(sources) == 0 {
			t.Fatal("pure technology package not found", directory, err)
		}
		for _, source := range sources {
			if strings.HasSuffix(source, "_test.go") {
				continue
			}
			parsed, err := parser.ParseFile(token.NewFileSet(), source, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, spec := range parsed.Imports {
				name, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					t.Fatal(err)
				}
				first, _, _ := strings.Cut(name, "/")
				if strings.Contains(first, ".") || name == "net/http" || name == "database/sql" || name == "os" {
					t.Errorf("%s imports %s", source, name)
				}
			}
		}
	}
}

func TestBusinessLayersCanUseOnlyPureTechnology(t *testing.T) {
	for _, source := range []string{
		"internal/modules/analysis/input/internal/domain/config.go",
		"internal/modules/analysis/input/internal/application/build.go",
	} {
		if got := violations(source, []string{module + "internal/platform/canonicaljson"}); len(got) != 0 {
			t.Errorf("pure technology rejected: %s %v", source, got)
		}
		if len(violations(source, []string{module + "internal/platform/database"})) == 0 {
			t.Errorf("infrastructure accepted: %s", source)
		}
	}
}

func TestForbiddenImportsAreDetected(t *testing.T) {
	for _, tc := range []struct{ path, dependency string }{
		{"cmd/api/main.go", module + "internal/platform/database"},
		{
			"internal/modules/tradingrecord/internal/domain/accountstate/snapshot.go",
			module + "internal/modules/tradingrecord/contract/ownerquery",
		},
		{
			"internal/modules/tradingrecord/contract/ownerquery/query.go",
			module + "internal/modules/tradingrecord/internal/domain/accountstate",
		},
		{
			"internal/modules/tradingrecord/internal/application/query.go",
			module + "internal/modules/tradingrecord",
		},
		{
			"internal/modules/tradingrecord/internal/application/book/create.go",
			module + "internal/modules/tradingrecord/internal/application/account",
		},
		{
			"internal/modules/tradingrecord/ownerread/internal/port/ownerquery.go",
			module + "internal/modules/tradingrecord/ownerread/internal/application/internal/ownerread",
		},
		{
			"internal/modules/analysis/internal/application/query.go",
			module + "internal/modules/tradingrecord/ownerread/internal/application/internal/ownerread",
		},
		{"internal/platform/database/pool.go", module + "internal/bootstrap"},
		{"internal/bootstrap/api.go", module + "internal/modules/tradingrecord/internal/adapter/postgres"},
		{"internal/modules/analysis/internal/application/run.go", "github.com/jackc/pgx/v5"},
		{"internal/modules/tradingrecord/module.go", module + "internal/modules/analysis/contract"},
		{"internal/bootstrap/api.go", module + "experiments/transactions"},
	} {
		if len(violations(tc.path, []string{tc.dependency})) == 0 {
			t.Errorf("forbidden dependency accepted: %s -> %s", tc.path, tc.dependency)
		}
	}
}
