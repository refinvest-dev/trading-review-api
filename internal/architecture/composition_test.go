package architecture_test

import "testing"

func TestCompositionImportsRejectReverseDependencies(t *testing.T) {
	const root = "internal/modules/tradingrecord/"

	for _, tc := range []struct {
		name       string
		path       string
		dependency string
	}{
		{"root to application", root + "account.go", root + "internal/application/account"},
		{"root to adapter", root + "module.go", root + "internal/adapter/outbound/postgres/account"},
		{"root to domain", root + "book.go", root + "internal/domain/book"},
		{"composition to root", root + "internal/composition/account.go", "internal/modules/tradingrecord"},
		{"composition to bootstrap", root + "internal/composition/account.go", "internal/bootstrap"},
		{"composition to foreign root", root + "internal/composition/account.go", "internal/modules/other"},
		{"composition to foreign adapter", root + "internal/composition/account.go", "internal/modules/other/internal/adapter/store"},
		{"domain to composition", root + "internal/domain/account/account.go", root + "internal/composition"},
		{"application to composition", root + "internal/application/account/create.go", root + "internal/composition"},
		{"port to composition", root + "internal/port/outbound/persistence/account.go", root + "internal/composition"},
		{"contract to composition", root + "contract/accountcreate/create.go", root + "internal/composition"},
		{"adapter to composition", root + "internal/adapter/outbound/postgres/account/store.go", root + "internal/composition"},
		{"adapter to root", root + "internal/adapter/outbound/postgres/account/store.go", "internal/modules/tradingrecord"},
		{"bootstrap to composition", "internal/bootstrap/queries.go", root + "internal/composition"},
		{"record to analysis contract", root + "internal/composition/account.go", "internal/modules/analysis/contract/lifecycle"},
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
		{"root to composition", root + "account.go", root + "internal/composition"},
		{"root to public contract", root + "owner_admission.go", root + "contract/importvalidate"},
		{"composition to application", root + "internal/composition/account.go", root + "internal/application/account"},
		{"composition to adapter", root + "internal/composition/account.go", root + "internal/adapter/outbound/postgres/account"},
		{"composition to port", root + "internal/composition/account.go", root + "internal/port/outbound/persistence"},
		{"composition to domain", root + "internal/composition/account.go", root + "internal/domain/account"},
		{"composition to public contract", root + "internal/composition/import_create_http.go", root + "contract/importcreate"},
		{"composition to runner", root + "internal/composition/account.go", "internal/platform/database"},
		{"application to port", root + "internal/application/account/create.go", root + "internal/port/outbound/persistence"},
		{"adapter to domain", root + "internal/adapter/outbound/postgres/account/store.go", root + "internal/domain/account"},
		{"analysis to record contract", "internal/modules/analysis/internal/composition/admission.go", root + "contract/revision"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := violations(tc.path, []string{module + tc.dependency}); len(got) != 0 {
				t.Fatalf("allowed dependency rejected: %s -> %s: %v", tc.path, tc.dependency, got)
			}
		})
	}
}
