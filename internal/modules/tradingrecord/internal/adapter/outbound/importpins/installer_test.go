package importpins

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func approvalFixture(f *supplyFixture) map[string]any {
	// Synthetic independent test authority; production issuance must not copy
	// candidate evidence into an approval record without executed review.
	return map[string]any{
		"schemaVersion": 1, "approvalID": "synthetic-approval-v1", "expectedReleaseSha256": f.anchor,
		"buildBindings": f.evidence["buildBindings"],
		"approvedBindings": []any{map[string]any{
			"profileID": f.approved.ProfileID, "policy": f.evidence["policy"], "versionSetJSON": f.approved.VersionSetJSON,
			"termsSnapshot":       map[string]any{"snapshotID": f.approved.TermsID, "sha256": f.approved.TermsSHA256},
			"supportReportSha256": f.approved.ReportSHA256,
		}},
	}
}

func TestInstalledProviderRejectsCoherentlyReboundActualTerms(t *testing.T) {
	f := newSupplyFixture(t)
	// Keep the independent approval tuple, while coherently rebuilding all
	// candidate digests for the same version label with different actual terms.
	f.terms["instruments"].([]any)[0].(map[string]any)["priceTick"] = "2.00"
	f.pack()
	o := installedFixture(t, f)
	if provider, err := LoadInstalledProvider(supplyContext(t), o); provider != nil || !errors.Is(err, ErrSupplyTrust) {
		t.Fatal("changed actual descriptor gained approval", err)
	}
}

func TestInstallerRejectsUnusedApprovalBinding(t *testing.T) {
	f := newSupplyFixture(t)
	o := installedFixture(t, f)
	record := approvalFixture(f)
	entry := supplyCopy(t, record["approvedBindings"].([]any)[0].(map[string]any))
	entry["profileID"] = "extra-profile"
	entry["policy"].(map[string]any)["dataPolicyVersion"] = "EXTRA_POLICY"
	record["approvedBindings"] = append(record["approvedBindings"].([]any), entry)
	writeApproval(t, o.ApprovalFile, record)
	if provider, err := LoadInstalledProvider(supplyContext(t), o); provider != nil || !errors.Is(err, ErrSupplyTrust) {
		t.Fatal("unused approval binding admitted", err)
	}
}

func installedFixture(t *testing.T, f *supplyFixture) Installation {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "artifacts")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for digest, raw := range f.raw {
		if err := os.WriteFile(filepath.Join(dir, digest+".json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	approval := filepath.Join(root, "approval.json")
	writeApproval(t, approval, approvalFixture(f))
	return Installation{ArtifactDirectory: dir, ApprovalFile: approval, ReleaseSHA256: f.anchor, ActualBuilds: f.builds}
}

func writeApproval(t *testing.T, path string, value any) {
	t.Helper()
	if err := os.WriteFile(path, supplyEncode(value), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestInstalledProviderSnapshotSurvivesInputChanges(t *testing.T) {
	f := newSupplyFixture(t)
	options := installedFixture(t, f)
	ctx, cancel := context.WithCancel(supplyContext(t))
	provider, err := LoadInstalledProvider(ctx, options)
	cancel()
	if err != nil || provider == nil {
		t.Fatal(err)
	}
	original, err := provider.Resolve(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for digest := range f.raw {
		if err := os.WriteFile(filepath.Join(options.ArtifactDirectory, digest+".json"), []byte("replaced"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(options.ApprovalFile, nil, 0600); err != nil {
		t.Fatal(err)
	}
	again, err := provider.Resolve(context.Background(), nil)
	if err != nil || again != original {
		t.Fatal("snapshot depended on live files", err)
	}
	if next, err := LoadInstalledProvider(supplyContext(t), options); next != nil || err == nil {
		t.Fatal("bad replacement installed")
	}
	again, err = provider.Resolve(context.Background(), nil)
	if err != nil || again != original {
		t.Fatal("failed candidate changed old provider")
	}
}

func TestInstallerRejectsPathsAndPartialInventories(t *testing.T) {
	for _, kind := range []string{"relative-root", "relative-approval", "approval-inside", "unc", "missing", "unreferenced", "bad-name", "extra-directory", "count", "build", "anchor", "cancel", "no-deadline"} {
		t.Run(kind, func(t *testing.T) {
			f := newSupplyFixture(t)
			o := installedFixture(t, f)
			ctx := supplyContext(t)
			switch kind {
			case "relative-root":
				o.ArtifactDirectory = "relative"
			case "relative-approval":
				o.ApprovalFile = "relative.json"
			case "approval-inside":
				o.ApprovalFile = filepath.Join(o.ArtifactDirectory, "approval.json")
			case "unc":
				o.ArtifactDirectory = `\\server\share`
			case "missing":
				if err := os.Remove(filepath.Join(o.ArtifactDirectory, f.anchor+".json")); err != nil {
					t.Fatal(err)
				}
			case "unreferenced":
				if err := os.WriteFile(filepath.Join(o.ArtifactDirectory, strings.Repeat("f", 64)+".json"), []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			case "bad-name":
				if err := os.WriteFile(filepath.Join(o.ArtifactDirectory, "README"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			case "extra-directory":
				if err := os.Mkdir(filepath.Join(o.ArtifactDirectory, "nested"), 0700); err != nil {
					t.Fatal(err)
				}
			case "count":
				for i := 0; i < 35; i++ {
					if err := os.WriteFile(filepath.Join(o.ArtifactDirectory, strings.Repeat("a", i+1)), nil, 0600); err != nil {
						t.Fatal(err)
					}
				}
			case "build":
				o.ActualBuilds.ComputeSHA256 = strings.Repeat("f", 64)
			case "anchor":
				o.ReleaseSHA256 = strings.Repeat("f", 64)
			case "cancel":
				c, cancel := context.WithCancel(ctx)
				cancel()
				ctx = c
			case "no-deadline":
				ctx = context.Background()
			}
			if p, err := LoadInstalledProvider(ctx, o); p != nil || err == nil {
				t.Fatal("invalid installation accepted")
			}
		})
	}
}

type faultyInstallationDirectory struct {
	names []string
	open  func(context.Context, string) (io.ReadCloser, error)
	close func() error
}

func (d faultyInstallationDirectory) Names(limit int) ([]string, error) {
	if limit != maxSupplyArtifacts+1 {
		panic("unbounded inventory")
	}
	return d.names, nil
}
func (d faultyInstallationDirectory) OpenRegular(ctx context.Context, name string) (io.ReadCloser, error) {
	return d.open(ctx, name)
}
func (d faultyInstallationDirectory) Close() error { return d.close() }

func TestInstallerCloseReadAndCancellationReturnNoPartialProvider(t *testing.T) {
	for _, kind := range []string{"approval-read", "approval-close", "approval-dir-close", "artifact-dir-close", "cancel-close"} {
		t.Run(kind, func(t *testing.T) {
			f := newSupplyFixture(t)
			o := installedFixture(t, f)
			ctx, cancel := context.WithCancel(supplyContext(t))
			defer cancel()
			closed := 0
			open := func(_ context.Context, path string) (installationDirectory, error) {
				isApproval := path == filepath.Dir(o.ApprovalFile)
				return faultyInstallationDirectory{names: func() []string {
					var names []string
					for key := range f.raw {
						names = append(names, key+".json")
					}
					return names
				}(),
					open: func(_ context.Context, name string) (io.ReadCloser, error) {
						raw := f.raw[strings.TrimSuffix(name, ".json")]
						if isApproval {
							raw = supplyEncode(approvalFixture(f))
						}
						var reader io.Reader = bytes.NewReader(raw)
						if isApproval && kind == "approval-read" {
							reader = errorInstallationReader{}
						}
						return supplyReader{Reader: reader, close: func() error {
							closed++
							if isApproval && kind == "approval-close" {
								return errors.New("secret path")
							}
							return nil
						}}, nil
					}, close: func() error {
						closed++
						if (isApproval && kind == "approval-dir-close") || (!isApproval && kind == "artifact-dir-close") {
							return errors.New("secret path")
						}
						if kind == "cancel-close" {
							cancel()
						}
						return nil
					}}, nil
			}
			p, err := loadInstalledProvider(ctx, o, open)
			expectedClosed := 7
			if kind == "approval-read" || kind == "approval-close" {
				expectedClosed = 2
			}
			if p != nil || err == nil || closed != expectedClosed || strings.Contains(err.Error(), "secret") {
				t.Fatal("partial/unsafe installation", err, closed)
			}
			if kind == "cancel-close" && !errors.Is(err, context.Canceled) {
				t.Fatal("cancellation lost", err)
			}
		})
	}
}

type errorInstallationReader struct{}

func (errorInstallationReader) Read([]byte) (int, error) { return 0, errors.New("secret path") }
