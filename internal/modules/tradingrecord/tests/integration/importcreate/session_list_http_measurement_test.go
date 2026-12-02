package importcreate_test

import (
	"context"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// This local measurement exercises full TLS response writes against disposable PostgreSQL data.
// The workload and limits are test inputs. The results are observations, with no timing assertions.
func TestImportSessionListHTTPMeasurement(t *testing.T) {
	if os.Getenv("TRADING_REVIEW_MEASURE_IMPORT_LIST") != "1" {
		t.Skip("set TRADING_REVIEW_MEASURE_IMPORT_LIST=1 for the local sizing measurement")
	}

	t.Run("baseline", func(t *testing.T) {
		h, server, token := listMeasurementServer(t)
		measureListPage(t, server, token, "empty", "?page=1&size=100", 1)
		measureListPage(t, server, token, "ordinary", "", 1)
		h.publishLargeSessionList(t, 5000, 0, strings.Repeat("x", 80))
		measureListPage(t, server, token, "large", "?size=100", 1)
		measureListPage(t, server, token, "two-large", "?size=100", 2)
	})
	t.Run("html-fields", func(t *testing.T) {
		h, server, token := listMeasurementServer(t)
		h.publishLargeSessionList(t, 5000, 0, strings.Repeat("&", 80))
		length := measureListPage(t, server, token, "html-fields", "?size=100", 1)
		if length != 98_074_335 {
			t.Fatalf("the escape-sensitive fixture grew to %d bytes", length)
		}
	})
	t.Run("dense-issues", func(t *testing.T) {
		h, server, token := listMeasurementServer(t)
		h.publishLargeSessionList(t, 0, 0, "")
		// A full page of short issues fits the stored byte caps but has many more JSON tokens.
		_, err := h.pool.Exec(h.ctx, `
WITH dense AS (
    SELECT jsonb_agg('{"code":"X","severity":"ERROR","artifactRole":"TRADE_HISTORY"}'::jsonb) AS issues
    FROM generate_series(1,15150)
)
UPDATE trading_ledger_revisions
SET quality_report_json = jsonb_set(quality_report_json, '{validationIssues}', dense.issues)
FROM dense`)
		if err != nil {
			t.Fatal(err)
		}
		measureListPage(t, server, token, "dense-issues", "?size=100", 1)
	})
}

func listMeasurementServer(t *testing.T) (*harness, *httptest.Server, string) {
	t.Helper()
	h := admissionSetup(t)
	h.seedSessionList(t, 100)
	identity := newImportHTTPIdentity(t)
	options := identity.options
	options.Callers[0].CreateImportAllowed = false
	options.Callers[0].ListImportSessionsAllowed = true
	options.RequestTimeout = 60 * time.Second
	server := importListServer(t, h.pool, h.runner, options, 128<<20)
	return h, server, identity.sign(importAudience, importListScope)
}

func measureListPage(t *testing.T, server *httptest.Server, token, name, query string, concurrent int) int64 {
	t.Helper()
	var capturedLength int64
	t.Run(name, func(t *testing.T) {
		var capture io.Writer = io.Discard
		if dir := os.Getenv("TRADING_REVIEW_IMPORT_LIST_CAPTURE_DIR"); dir != "" && concurrent == 1 {
			file, err := os.OpenFile(filepath.Join(dir, name+".json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if err != nil {
				t.Fatal("could not create measurement capture", err)
			}
			t.Cleanup(func() {
				if err := file.Close(); err != nil {
					t.Error(err)
				}
			})
			capture = file
		}

		requests := make([]func(), concurrent)
		var group sync.WaitGroup
		for index := range requests {
			r := importListRequest(t, server.URL, request().BookID, query, token, nil)
			requests[index] = func() {
				res, err := server.Client().Do(r)
				if err != nil {
					t.Error("list transport failed", err)
					return
				}
				defer res.Body.Close()
				length, err := io.Copy(capture, res.Body)
				if err != nil || res.StatusCode != 200 || res.ContentLength != length {
					t.Errorf("HTTP %d, read %d of %d bytes, error %v", res.StatusCode, length, res.ContentLength, err)
					return
				}
				t.Logf("response body bytes %d", length)
				if concurrent == 1 {
					capturedLength = length
				}
			}
		}

		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		ctx, stop := context.WithCancel(t.Context())
		peak := make(chan uint64, 1)
		go sampleListHeap(ctx, before.HeapAlloc, peak)

		started := time.Now()
		for _, execute := range requests {
			group.Go(execute)
		}
		group.Wait()
		elapsed := time.Since(started)
		stop()
		runtime.ReadMemStats(&after)
		maxHeap := max(<-peak, after.HeapAlloc)
		t.Logf("requests=%d elapsed=%v sampled peak heap above baseline=%d total allocations bytes=%d",
			concurrent, elapsed, maxHeap-before.HeapAlloc, after.TotalAlloc-before.TotalAlloc)
	})
	return capturedLength
}

func sampleListHeap(ctx context.Context, peak uint64, result chan<- uint64) {
	ticker := time.NewTicker(15 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			var stat runtime.MemStats
			runtime.ReadMemStats(&stat)
			peak = max(peak, stat.HeapAlloc)
		case <-ctx.Done():
			result <- peak
			return
		}
	}
}
