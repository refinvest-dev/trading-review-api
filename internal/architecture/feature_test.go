package architecture_test

import (
	"strings"
	"testing"
)

// moduleFolders are the module directories that are not feature packages (ADR-0008).
var moduleFolders = map[string]bool{
	"contract": true,
	"internal": true,
	"tests":    true,
	"testdata": true,
}

// sharedValues are the domain packages that several tradingrecord features use. They hold identifiers,
// values and pure rules only, so an Aggregate can move into its feature without them following it.
var sharedValues = map[string]bool{
	"internal/modules/tradingrecord/internal/domain/accountstate": true,
	"internal/modules/tradingrecord/internal/domain/bookstate":    true,
	"internal/modules/tradingrecord/internal/domain/displayname":  true,
	"internal/modules/tradingrecord/internal/domain/ident":        true,
	"internal/modules/tradingrecord/internal/domain/lifecycle":    true,
	"internal/modules/tradingrecord/internal/domain/rawartifact":  true,
	"internal/modules/tradingrecord/internal/domain/versionset":   true,
}

// sharedValueViolation allows a shared value package the standard library and its siblings only.
func sharedValueViolation(path, name string) bool {
	if !sharedValues[path[:strings.LastIndex(path, "/")]] {
		return false
	}
	first, _, _ := strings.Cut(name, "/")
	return strings.Contains(first, ".") && !sharedValues[strings.TrimPrefix(name, module)]
}

// featureOf returns the feature directory of a package below internal/modules/<module>/ and the rest of
// its path. Both are empty for the module root, its contracts and its shared internal packages.
func featureOf(directory string) (feature, rest string) {
	parts := strings.SplitN(directory, "/", 5)
	if len(parts) < 4 || parts[0] != "internal" || parts[1] != "modules" || moduleFolders[parts[3]] {
		return "", ""
	}
	feature = strings.Join(parts[:4], "/")
	if len(parts) == 5 {
		rest = parts[4]
	}
	return feature, rest
}

// featureViolations checks the feature packages of ADR-0008. The compiler already keeps
// <feature>/internal private; these rules cover the directions that the compiler accepts.
func featureViolations(path, local string) []string {
	var found []string

	directory := path[:strings.LastIndex(path, "/")]
	source, sourceRest := featureOf(directory)
	target, targetRest := featureOf(local)

	if source != "" && sourceRest != "" && sourceRest != "internal" && !strings.HasPrefix(sourceRest, "internal/") {
		found = append(found, "feature exposes a second public package")
	}

	if target != "" && targetRest == "" {
		root := target[:strings.LastIndex(target, "/")]
		composition := root + "/internal/composition"
		if directory != root &&
			directory != composition && !strings.HasPrefix(directory, composition+"/") &&
			directory != "internal/bootstrap" && !strings.HasPrefix(directory, "internal/bootstrap/") {
			found = append(found, "feature assembly imported outside composition")
		}
	}

	if source == "" {
		return found
	}

	root := source[:strings.LastIndex(source, "/")]
	switch {
	case local == root:
		found = append(found, "feature imports its module root")
	case local == root+"/internal/composition" || strings.HasPrefix(local, root+"/internal/composition/"):
		found = append(found, "feature imports module composition")
	case local == "internal/bootstrap" || strings.HasPrefix(local, "internal/bootstrap/"):
		found = append(found, "feature imports bootstrap")
	case strings.HasPrefix(local+"/", root+"/internal/application/"):
		found = append(found, "feature imports another capability's application")
	case strings.HasPrefix(local, "internal/modules/") && !strings.HasPrefix(local, root+"/") &&
		!strings.Contains(local, "/contract/"):
		found = append(found, "feature imports another module implementation")
	}

	return found
}

func TestFeatureImportsRejectReverseDependencies(t *testing.T) {
	const (
		root    = "internal/modules/tradingrecord/"
		feature = root + "deletion/"
		private = feature + "internal/"
	)

	for _, tc := range []struct{ name, path, dependency, want string }{
		{"assembly to module root", feature + "book.go", "internal/modules/tradingrecord", "feature imports its module root"},
		{"adapter to module root", private + "adapter/postgres/bookdeletion/store.go", "internal/modules/tradingrecord", "feature imports its module root"},
		{"assembly to module composition", feature + "book.go", root + "internal/composition", "feature imports module composition"},
		{"adapter to module composition", private + "adapter/compute/client.go", root + "internal/composition", "feature imports module composition"},
		{"assembly to bootstrap", feature + "book.go", "internal/bootstrap", "feature imports bootstrap"},
		{"assembly to unmoved application", feature + "artifact.go", root + "internal/application/analyticsrevision", "feature imports another capability's application"},
		{"assembly to another feature", feature + "book.go", root + "account", "feature assembly imported outside composition"},
		{"implementation to its own assembly", private + "adapter/http/rawdelete/handler.go", root + "deletion", "feature assembly imported outside composition"},
		{"shared internal to feature", root + "internal/bookscope/locks.go", root + "deletion", "feature assembly imported outside composition"},
		{"analysis to record feature", "internal/modules/analysis/deletion/internal/adapter/postgres/bookdeletion/store.go", root + "deletion", "feature assembly imported outside composition"},
		{"analysis composition to record feature", "internal/modules/analysis/internal/composition/deletion.go", root + "deletion", "feature assembly imported outside composition"},
		{"account state to business domain", root + "internal/domain/accountstate/snapshot.go", root + "internal/domain/normalizationrun", "shared value imports business or external code"},
		{"book state to business domain", root + "internal/domain/bookstate/snapshot.go", root + "internal/domain/normalizationrun", "shared value imports business or external code"},
		{"shared value to business domain", root + "internal/domain/ident/ident.go", root + "internal/domain/normalizationrun", "shared value imports business or external code"},
		{"shared value to platform", root + "internal/domain/versionset/versions.go", "internal/platform/canonicaljson", "shared value imports business or external code"},
		{"analysis assembly to record feature", "internal/modules/analysis/deletion/deletion.go", root + "deletion", "feature assembly imported outside composition"},
		{"analysis assembly to record internal", "internal/modules/analysis/deletion/deletion.go", root + "internal/domain/bookstate", "feature imports another module implementation"},
		{"analysis input to analysis deletion", "internal/modules/analysis/input/input.go", "internal/modules/analysis/deletion", "feature assembly imported outside composition"},
		{"record feature to analysis feature", feature + "book.go", "internal/modules/analysis/deletion", "record imports analysis"},
		{"analysis preparation to analysis input", "internal/modules/analysis/preparation/preparation.go", "internal/modules/analysis/input", "feature assembly imported outside composition"},
		{"analysis preparation to record feature", "internal/modules/analysis/preparation/preparation.go", root + "analysisadmission", "feature assembly imported outside composition"},
		{"analysis submission to analysis preparation", "internal/modules/analysis/submission/submission.go", "internal/modules/analysis/preparation", "feature assembly imported outside composition"},
		{"analysis submission application to its adapter", "internal/modules/analysis/submission/internal/application/submit.go", "internal/modules/analysis/submission/internal/adapter/compute", "business layer imports infrastructure"},
		{"analysis tracking to analysis submission", "internal/modules/analysis/tracking/tracking.go", "internal/modules/analysis/submission", "feature assembly imported outside composition"},
		{"analysis publication to analysis tracking", "internal/modules/analysis/publication/publication.go", "internal/modules/analysis/tracking", "feature assembly imported outside composition"},
		{"analysis results to record feature", "internal/modules/analysis/resultquery/resultquery.go", root + "analysisreview", "feature assembly imported outside composition"},
		{"analysis publication to record feature", "internal/modules/analysis/publication/publication.go", root + "analysisadmission", "feature assembly imported outside composition"},
		{"analysis publication application to its adapter", "internal/modules/analysis/publication/internal/application/receive.go", "internal/modules/analysis/publication/internal/adapter/compute", "business layer imports infrastructure"},
		{"workflow to analysis feature", "internal/workflow/application/deletion/book.go", "internal/modules/analysis/deletion", "feature assembly imported outside composition"},
		{"workflow to feature", "internal/workflow/application/deletion/book.go", root + "deletion", "feature assembly imported outside composition"},
		{"assembly to another module", feature + "book.go", "internal/modules/other", "feature imports another module implementation"},
		{"assembly to analysis contract", feature + "book.go", "internal/modules/analysis/contract/analyticsinput", "record imports analysis"},
		{"bootstrap to feature implementation", "internal/bootstrap/book_deletion.go", private + "application/bookdeletion", "bootstrap imports nested module internal"},
		{"domain outside internal", feature + "domain/request.go", "time", "feature exposes a second public package"},
		{"feature domain to its port", private + "domain/request.go", private + "port", "domain imports non-domain module code"},
		{"feature domain to another feature domain", private + "domain/request.go", root + "account/internal/domain", "domain imports non-domain module code"},
		{"feature application to its adapter", private + "application/bookdeletion/admit.go", private + "adapter/postgres/bookdeletion", "business layer imports infrastructure"},
		{"feature application to pgx", private + "application/bookdeletion/admit.go", "github.com/jackc/pgx/v5", "business layer imports infrastructure"},
		{"feature port to database", private + "port/book.go", "internal/platform/database", "business layer imports infrastructure"},
		{"bootstrap to feature test support", "internal/bootstrap/normalization_worker.go", root + "normalization/testsupport", "runtime imports test/experiment support"},
		{"assembly to its test support", root + "normalization/result.go", root + "normalization/testsupport", "runtime imports test/experiment support"},
		{"feature to another feature", root + "deletion/book.go", root + "normalization", "feature assembly imported outside composition"},
		{"import assembly to its test support", root + "importing/create.go", root + "importing/testsupport", "runtime imports test/experiment support"},
		{"owner read assembly to its test support", root + "ownerread/list.go", root + "ownerread/testsupport", "runtime imports test/experiment support"},
		{"owner read to unmoved application", root + "ownerread/internal/application/book/get.go", root + "internal/application/analyticsrevision", "feature imports another capability's application"},
		{"account creation to its test support", root + "account/create.go", root + "account/testsupport", "runtime imports test/experiment support"},
		{"account creation to owner reads", root + "account/create.go", root + "ownerread", "feature assembly imported outside composition"},
		{"bootstrap to account implementation", "internal/bootstrap/owner_http.go", root + "account/internal/application", "bootstrap imports nested module internal"},
		{"book creation to its test support", root + "book/create.go", root + "book/testsupport", "runtime imports test/experiment support"},
		{"book creation to account creation", root + "book/create.go", root + "account", "feature assembly imported outside composition"},
		{"book creation to owner read implementation", root + "book/internal/application/create.go", root + "ownerread", "feature assembly imported outside composition"},
		{"import use case to unmoved application", root + "importing/internal/application/application.go", root + "internal/application/analyticsrevision", "feature imports another capability's application"},
		{"shared adapter to feature", root + "internal/adapter/outbound/postgres/analyticsrevision/reader.go", root + "normalization", "feature assembly imported outside composition"},
		{"contract to feature", root + "contract/bookdelete/delete.go", root + "deletion", "contract imports implementation or external SDK"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := violations(tc.path, []string{importPath(tc.dependency)})
			for _, violation := range got {
				if violation == tc.want {
					return
				}
			}
			t.Fatalf("%s -> %s: want %q, got %v", tc.path, tc.dependency, tc.want, got)
		})
	}
}

func TestFeatureImportsAllowOwnedAssembly(t *testing.T) {
	const (
		root    = "internal/modules/tradingrecord/"
		feature = root + "deletion/"
		private = feature + "internal/"
	)

	for _, tc := range []struct{ name, path, dependency string }{
		{"bootstrap to analysis feature", "internal/bootstrap/book_deletion.go", "internal/modules/analysis/deletion"},
		{"analysis feature to record contract", "internal/modules/analysis/input/input.go", root + "contract/analyticsrevision"},
		{"analysis preparation to revision file contract", "internal/modules/analysis/preparation/preparation.go", root + "contract/revisionfiles"},
		{"bootstrap to analysis preparation", "internal/bootstrap/analysis_preparation.go", "internal/modules/analysis/preparation"},
		{"bootstrap to analysis submission", "internal/bootstrap/analysis_submission.go", "internal/modules/analysis/submission"},
		{"analysis submission to record contract", "internal/modules/analysis/submission/submission.go", root + "contract/analysisadmission"},
		{"bootstrap to analysis tracking", "internal/bootstrap/analysis_tracking.go", "internal/modules/analysis/tracking"},
		{"analysis tracking to record contract", "internal/modules/analysis/tracking/tracking.go", root + "contract/analysisadmission"},
		{"bootstrap to analysis publication", "internal/bootstrap/analysis_publication.go", "internal/modules/analysis/publication"},
		{"analysis publication to record contract", "internal/modules/analysis/publication/publication.go", root + "contract/analyticsrevision"},
		{"bootstrap to analysis results", "internal/bootstrap/analysis_http.go", "internal/modules/analysis/resultquery"},
		{"bootstrap to revision facts", "internal/bootstrap/analysis_http.go", root + "analysisreview"},
		{"analysis results to record contract", "internal/modules/analysis/resultquery/resultquery.go", root + "contract/analysisreview"},
		{"bootstrap to feature", "internal/bootstrap/book_deletion.go", root + "deletion"},
		{"feature to shared run domain", root + "normalization/internal/application/dispatch.go", root + "internal/domain/normalizationrun"},
		{"module root to feature", root + "owner_admission.go", root + "importing"},
		{"module composition to feature", root + "internal/composition/owner_admission.go", root + "deletion"},
		{"assembly to its application", feature + "book.go", private + "application/bookdeletion"},
		{"assembly to its adapter", feature + "book.go", private + "adapter/postgres/bookdeletion"},
		{"assembly to shared adapter", feature + "storage.go", root + "internal/adapter/outbound/storage/rawlocal"},
		{"assembly to shared value", feature + "storage.go", root + "internal/domain/ident"},
		{"session domain to shared value", root + "importing/internal/domain/parent.go", root + "internal/domain/lifecycle"},
		{"owner read policy to shared value", root + "ownerread/internal/domain/book_scope.go", root + "internal/domain/accountstate"},
		{"shared value to shared value", root + "internal/domain/lifecycle/lifecycle.go", root + "internal/domain/ident"},
		{"import adapter to its pin codec", root + "importing/internal/adapter/postgres/receipt.go", root + "importing/internal/adapter/importpins"},
		{"module composition to account creation", root + "internal/composition/create_admission.go", root + "account"},
		{"module composition to book creation", root + "internal/composition/create_admission.go", root + "book"},
		{"book creation to shared guard locks", root + "book/internal/adapter/postgres/store.go", root + "internal/adapter/outbound/postgres/bookscope"},
		{"account creation to shared value", root + "account/create.go", root + "internal/domain/accountstate"},
		{"bootstrap to owner reads", "internal/bootstrap/ownerqueries.go", root + "ownerread"},
		{"import handler to shared owner transport", root + "importing/internal/adapter/http/importsession/get.go", root + "internal/adapter/inbound/http/ownertransport"},
		{"assembly to contract", feature + "book.go", root + "contract/bookdelete"},
		{"assembly to runner", feature + "artifact.go", "internal/platform/database"},
		{"application to its port", private + "application/bookdeletion/admit.go", private + "port"},
		{"application to shared domain", private + "application/bookdeletion/admit.go", root + "internal/domain/bookstate"},
		{"application to its private helper", private + "application/bookdeletion/admit.go", private + "application/internal/receipt"},
		{"application to its domain", private + "application/admit.go", private + "domain"},
		{"domain to its own domain", private + "domain/request/request.go", private + "domain/state"},
		{"domain to shared domain", private + "domain/request.go", root + "internal/domain/accountstate"},
		{"adapter to shared adapter", private + "adapter/postgres/bookdeletion/store.go", root + "internal/adapter/outbound/postgres/bookscope"},
		{"adapter to sibling adapter", private + "adapter/postgres/bookdeletion/store.go", private + "adapter/postgres/deletionworkset"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := violations(tc.path, []string{importPath(tc.dependency)}); len(got) != 0 {
				t.Fatalf("allowed dependency rejected: %s -> %s: %v", tc.path, tc.dependency, got)
			}
		})
	}
}

// importPath expands repository packages; standard library and SDK paths are used as written.
func importPath(dependency string) string {
	if strings.HasPrefix(dependency, "internal/") {
		return module + dependency
	}
	return dependency
}
