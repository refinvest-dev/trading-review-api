package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	publicationcontract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/publication"
	submissioncontract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/submission"
	trackingcontract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/tracking"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
)

func TestAnalysisWorkerTurnsAReasonIntoAnAlert(t *testing.T) {
	for _, tc := range []struct {
		alerts []operatorAlert
		err    error
		code   string
	}{
		{submissionAlerts, submissioncontract.ErrCreateHeld, alertCreateHeld},
		{submissionAlerts, submissioncontract.ErrAccessRefused, alertAccessRefused},
		{submissionAlerts, submissioncontract.ErrDefect, alertDispatchDefect},
		{submissionAlerts, submissioncontract.ErrUnavailable, ""},
		{submissionAlerts, nil, ""},
		{trackingAlerts, trackingcontract.ErrPollHeld, alertPollHeld},
		{trackingAlerts, trackingcontract.ErrAccessRefused, alertAccessRefused},
		{trackingAlerts, trackingcontract.ErrDefect, alertDispatchDefect},
		{trackingAlerts, trackingcontract.ErrUnavailable, ""},
		{publicationAlerts, publicationcontract.ErrHeld, alertPollHeld},
		{publicationAlerts, publicationcontract.ErrAccessRefused, alertAccessRefused},
		{publicationAlerts, publicationcontract.ErrAcknowledgement, alertAcknowledgement},
		{publicationAlerts, publicationcontract.ErrDefect, alertDispatchDefect},
		{publicationAlerts, publicationcontract.ErrUnavailable, ""},
	} {
		var log bytes.Buffer
		tick := alertingTick(func(context.Context) (bool, error) { return true, tc.err }, tc.alerts,
			slog.New(slog.NewJSONHandler(&log, nil)))
		handled, err := tick(t.Context())
		if !handled {
			t.Fatal(tc.err, "handled lost")
		}
		if tc.code == "" {
			if !errors.Is(err, tc.err) || (err == nil) != (tc.err == nil) || log.Len() != 0 {
				t.Fatal(tc.err, err, log.String())
			}
			continue
		}
		// The outcome is stored, so the round goes on; only the fixed code is logged.
		if err != nil || !strings.Contains(log.String(), `"level":"ERROR"`) ||
			!strings.Contains(log.String(), `"msg":"`+analysisAlert+`","code":"`+tc.code+`"}`) {
			t.Fatal(tc.err, err, log.String())
		}
	}
}

func TestAnalysisUpkeepSweepsAndRepeatsTheHeldAlert(t *testing.T) {
	var log bytes.Buffer
	var sweepErr, countErr error
	removed, held, polls := 2, 3, 0
	upkeep := analysisUpkeep(
		func(context.Context) (int, error) { return removed, sweepErr },
		[]heldRuns{
			{alertCreateHeld, func(context.Context) (int, error) { return held, countErr }},
			{alertPollHeld, func(context.Context) (int, error) { return polls, nil }},
		},
		slog.New(slog.NewJSONHandler(&log, nil)))

	for range 2 {
		log.Reset()
		handled, err := upkeep(t.Context())
		if handled || err != nil || !strings.Contains(log.String(), `"code":"create_held","runs":3`) ||
			!strings.Contains(log.String(), `"msg":"analysis_temporaries_removed","files":2`) {
			t.Fatal(handled, err, log.String())
		}
	}

	log.Reset()
	removed, held = 0, 0
	if handled, err := upkeep(t.Context()); handled || err != nil || log.Len() != 0 {
		t.Fatal(handled, err, log.String())
	}

	// A sweep that fails does not hide the held Runs.
	sweepErr, held = errors.New("sweep"), 1
	if _, err := upkeep(t.Context()); !errors.Is(err, sweepErr) || !strings.Contains(log.String(), `"runs":1`) {
		t.Fatal(err, log.String())
	}
	// Nor does a count that fails hide the other one.
	sweepErr, countErr, held, polls = nil, errors.New("count"), 0, 4
	if _, err := upkeep(t.Context()); !errors.Is(err, countErr) ||
		!strings.Contains(log.String(), `"code":"poll_held","runs":4`) {
		t.Fatal(err, log.String())
	}
}

// idleListener accepts nothing until it is closed, so the test needs no socket.
type idleListener struct {
	closed chan struct{}
	once   sync.Once
}

func (l *idleListener) Accept() (net.Conn, error) {
	<-l.closed
	return nil, net.ErrClosed
}

func (l *idleListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *idleListener) Addr() net.Addr { return &net.TCPAddr{} }

// A tick that outlives the drain and the forced join leaves the pool open: the runtime here has none, so
// closing it would panic.
func TestUnjoinedJobWorkerKeepsItsResources(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	job := &workerJob{name: "analysis_submit", timeout: time.Minute, interval: time.Hour}
	job.tick = func(context.Context) (bool, error) {
		close(started)
		<-release
		return false, nil
	}
	var log bytes.Buffer
	var closed bool
	worker := &jobWorker{
		name: "analysis", jobs: []*workerJob{job}, drain: 10 * time.Millisecond,
		closes: []func(){func() { closed = true }},
	}
	r := &runtime{
		cfg: config.Config{
			Role: config.Worker, DrainTimeout: 10 * time.Millisecond, ForceJoinTimeout: 10 * time.Millisecond,
			ReadHeaderTimeout: time.Second, WriteTimeout: time.Second, IdleTimeout: time.Second,
		},
		logger: slog.New(slog.NewJSONHandler(&log, nil)), handler: http.NotFoundHandler(), jobs: worker,
	}
	listener := &idleListener{closed: make(chan struct{})}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	result := make(chan error, 1)
	go func() { result <- r.serve(ctx, listener) }()
	<-started
	stop()

	select {
	case err := <-result:
		if !errors.Is(err, errWorkerUndrained) || closed ||
			!strings.Contains(log.String(), `"code":"analysis_not_joined"`) {
			t.Fatal(err, closed, log.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not return")
	}
}
