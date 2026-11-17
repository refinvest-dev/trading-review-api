package memberauthority_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/experiments/memberauthority/internal/authority"
)

func TestStalledBodyCannotOutliveTheAuthorityBudget(t *testing.T) {
	h, key := setup(t)
	exited := make(chan struct{})
	h.mu.Lock()
	h.serve = func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, `{"active":`)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(exited)
	}
	h.mu.Unlock()
	c := client(t, h, fixed(key), 250*time.Millisecond)
	decision, err := c.Check(context.Background(), h.fixture.Expected)
	if !errors.Is(err, authority.ErrUnavailable) || decision.MemberID != "" {
		t.Fatal("partial/stalled body became an authority decision")
	}

	select {
	case <-exited:
	case <-time.After(2 * time.Second):
		t.Fatal("body reader/fixture handler did not join")
	}
}
