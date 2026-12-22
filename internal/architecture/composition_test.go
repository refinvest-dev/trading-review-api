package architecture_test

import "testing"

func TestCompositionImportsRejectReverseDependencies(t *testing.T) {
	const root = "internal/modules/tradingrecord/"

	for _, tc := range []struct {
		name       string
		path       string
		dependency string
	}{
		{"root to application", root + "book.go", root + "internal/application/book"},
		{"root to adapter", root + "module.go", root + "internal/adapter/outbound/postgres/book"},
		{"root to domain", root + "book.go", root + "internal/domain/book"},
		{"composition to root", root + "internal/composition/book.go", "internal/modules/tradingrecord"},
		{"composition to bootstrap", root + "internal/composition/book.go", "internal/bootstrap"},
		{"composition to foreign root", root + "internal/composition/book.go", "internal/modules/other"},
		{"composition to foreign adapter", root + "internal/composition/book.go", "internal/modules/other/internal/adapter/store"},
		{"domain to composition", root + "internal/domain/account/account.go", root + "internal/composition"},
		{"application to composition", root + "internal/application/book/create.go", root + "internal/composition"},
		{"port to composition", root + "internal/port/outbound/persistence/account.go", root + "internal/composition"},
		{"contract to composition", root + "contract/accountcreate/create.go", root + "internal/composition"},
		{"adapter to composition", root + "internal/adapter/outbound/postgres/book/store.go", root + "internal/composition"},
		{"adapter to root", root + "internal/adapter/outbound/postgres/book/store.go", "internal/modules/tradingrecord"},
		{"bootstrap to composition", "internal/bootstrap/queries.go", root + "internal/composition"},
		{"record to analysis contract", root + "internal/composition/book.go", "internal/modules/analysis/contract/lifecycle"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := violations(tc.path, []string{module + tc.dependency}); len(got) == 0 {
				t.Fatalf("forbidden dependency accepted: %s -> %s", tc.path, tc.dependency)
			}
		})
	}
}

func TestCompositionImportsAllowOwnedAssembly(t *testing.T) {
	const root = "internal/modules/tradingrecord/"

	for _, tc := range []struct {
		name       string
		path       string
		dependency string
	}{
		{"root to composition", root + "book.go", root + "internal/composition"},
		{"root to public contract", root + "owner_admission.go", root + "contract/importvalidate"},
		{"composition to application", root + "internal/composition/book.go", root + "internal/application/book"},
		{"composition to adapter", root + "internal/composition/book.go", root + "internal/adapter/outbound/postgres/book"},
		{"composition to port", root + "internal/composition/book.go", root + "internal/port/outbound/persistence"},
		{"composition to domain", root + "internal/composition/book.go", root + "internal/domain/account"},
		{"composition to public contract", root + "internal/composition/import_admission.go", root + "contract/importcreate"},
		{"composition to runner", root + "internal/composition/book.go", "internal/platform/database"},
		{"application to port", root + "internal/application/book/create.go", root + "internal/port/outbound/persistence"},
		{"adapter to domain", root + "internal/adapter/outbound/postgres/book/store.go", root + "internal/domain/account"},
		{"analysis to record contract", "internal/modules/analysis/internal/composition/admission.go", root + "contract/revision"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := violations(tc.path, []string{module + tc.dependency}); len(got) != 0 {
				t.Fatalf("allowed dependency rejected: %s -> %s: %v", tc.path, tc.dependency, got)
			}
		})
	}
}
