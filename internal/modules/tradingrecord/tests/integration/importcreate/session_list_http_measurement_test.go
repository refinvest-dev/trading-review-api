package importcreate_test

import (
	"context"
	"io"
	"os"
	"runtime"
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
	h := admissionSetup(t)
	h.seedSessionList(t, 100)
	identity := newImportHTTPIdentity(t)
	options := identity.options
	options.Callers[0].CreateImportAllowed = false
	options.Callers[0].ListImportSessionsAllowed = true
	options.RequestTimeout = 60 * time.Second
	server := importListServer(t, h.pool, h.runner, options, 128<<20)
	token := identity.sign(importAudience, importListScope)

	measure := func(name, query string, concurrent int) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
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
					length, err := io.Copy(io.Discard, res.Body)
					if err != nil || res.StatusCode != 200 || res.ContentLength != length {
						t.Errorf("HTTP %d, read %d of %d bytes, error %v", res.StatusCode, length, res.ContentLength, err)
						return
					}
					t.Logf("response body bytes %d", length)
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
	}

	measure("empty", "?page=1&size=100", 1)
	measure("ordinary", "", 1)
	h.publishLargeSessionList(t, 5000, 0)
	measure("large", "?size=100", 1)
	measure("two-large", "?size=100", 2)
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
