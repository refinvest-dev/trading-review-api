package config

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const analysisWorkerPrefix = "TRADING_REVIEW_ANALYSIS_WORKER_"

const (
	// maxAnalysisInputBytes is Compute's default input limit. A larger file could never be sent.
	maxAnalysisInputBytes  = 512 << 20
	maxAnalysisPayload     = 512 << 20
	maxAnalysisPrepare     = 16
	maxAnalysisSubmit      = 16
	spareAnalysisConns     = 2
	maxAnalysisSweepPeriod = 12 * time.Hour
)

// AnalysisWorker configures the mode that takes admitted analysis Runs to a confirmed Compute job. The input
// root, key and grant secret must match the API process that serves the input grants, the input root also
// matches the deletion Workers' ANALYSIS_INPUT_ROOT, and WorkspaceRoot is the lock and deletion marker root
// that Book deletion uses.
type AnalysisWorker struct {
	InputRoot, WorkspaceRoot                 string
	KeyFile, KeyVersion                      string
	GrantSecretFile, GrantBaseURL            string
	ComputeOrigin, ComputeCAFile, ComputeKey string
	RequestTimeout, PrepareLease             time.Duration
	SubmitLease                              time.Duration
	// Interval is the idle wait of each stage; SweepInterval is the wait between two rounds of upkeep.
	Interval, SweepInterval time.Duration
	// MaxInputBytes limits each input file and MaxPayloadBytes the result a create asks for.
	MaxInputBytes, MaxPayloadBytes int64
	// PrepareConcurrency bounds the preparations in memory, SubmitConcurrency the creates in flight.
	PrepareConcurrency, SubmitConcurrency int
}

func loadAnalysisWorker(get func(key, fallback string) string) (*AnalysisWorker, error) {
	value := func(name string) string { return get(analysisWorkerPrefix+name, "") }
	c := &AnalysisWorker{
		InputRoot: value("INPUT_ROOT"), WorkspaceRoot: value("WORKSPACE_ROOT"),
		KeyFile: value("KEY_FILE"), KeyVersion: value("KEY_VERSION"),
		GrantSecretFile: value("GRANT_SECRET_FILE"), GrantBaseURL: value("GRANT_BASE_URL"),
		ComputeOrigin: value("COMPUTE_ORIGIN"), ComputeCAFile: value("COMPUTE_CA_FILE"),
		ComputeKey: get("REFINVEST_INTERNAL_API_KEY", ""),
	}

	// None of these defaults is a measured optimum; engineering/ANALYSIS_WORKER_VERIFICATION.md says what
	// was measured.
	for _, item := range []struct {
		name, fallback string
		value          *time.Duration
	}{
		{"REQUEST_TIMEOUT", "20s", &c.RequestTimeout},
		{"PREPARE_LEASE", "15m", &c.PrepareLease},
		{"SUBMIT_LEASE", "1m", &c.SubmitLease},
		{"INTERVAL", "5s", &c.Interval},
		{"SWEEP_INTERVAL", "1h", &c.SweepInterval},
	} {
		parsed, err := time.ParseDuration(get(analysisWorkerPrefix+item.name, item.fallback))
		if err != nil {
			return nil, fmt.Errorf("invalid %s%s", analysisWorkerPrefix, item.name)
		}
		*item.value = parsed
	}
	for _, item := range []struct {
		name  string
		bytes *int64
	}{
		{"MAX_INPUT_BYTES", &c.MaxInputBytes},
		{"MAX_PAYLOAD_BYTES", &c.MaxPayloadBytes},
	} {
		parsed, err := strconv.ParseInt(get(analysisWorkerPrefix+item.name, "104857600"), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid %s%s", analysisWorkerPrefix, item.name)
		}
		*item.bytes = parsed
	}
	for _, item := range []struct {
		name  string
		count *int
	}{
		{"PREPARE_CONCURRENCY", &c.PrepareConcurrency},
		{"SUBMIT_CONCURRENCY", &c.SubmitConcurrency},
	} {
		parsed, err := strconv.Atoi(get(analysisWorkerPrefix+item.name, "1"))
		if err != nil {
			return nil, fmt.Errorf("invalid %s%s", analysisWorkerPrefix, item.name)
		}
		*item.count = parsed
	}

	return c, c.validate()
}

// minConns leaves one connection for each stage loop, one for upkeep and one for the readiness probe.
func (c AnalysisWorker) minConns() int32 {
	return int32(c.PrepareConcurrency + c.SubmitConcurrency + spareAnalysisConns)
}

func (c AnalysisWorker) validate() error {
	for _, path := range []string{c.InputRoot, c.WorkspaceRoot, c.KeyFile, c.GrantSecretFile} {
		if !filepath.IsAbs(path) {
			return fmt.Errorf("analysis worker requires absolute storage, key and secret paths")
		}
	}
	if c.ComputeCAFile != "" && !filepath.IsAbs(c.ComputeCAFile) {
		return fmt.Errorf("analysis worker requires an absolute Compute CA path")
	}
	if c.KeyVersion == "" || utf8.RuneCountInString(c.KeyVersion) > 80 ||
		c.GrantBaseURL == "" || c.ComputeOrigin == "" {
		return fmt.Errorf("analysis worker requires key, grant and Compute identity")
	}
	if len(c.ComputeKey) == 0 || len(c.ComputeKey) > 512 ||
		strings.ContainsFunc(c.ComputeKey, func(r rune) bool { return r < '!' || r > '~' }) {
		return fmt.Errorf("invalid analysis worker Compute credential")
	}
	// A lease has to outlast the grant issue, one Compute call and the write that follows.
	if c.RequestTimeout < time.Millisecond || c.RequestTimeout > 5*time.Minute ||
		c.PrepareLease < 3*c.RequestTimeout || c.SubmitLease < 3*c.RequestTimeout ||
		c.PrepareLease%time.Millisecond != 0 || c.SubmitLease%time.Millisecond != 0 ||
		c.Interval < time.Millisecond {
		return fmt.Errorf("invalid analysis worker timing")
	}
	// A temporary input file a stopped process left has to go within 24 hours (ADR-105 C4), also when one
	// round of upkeep finds a writer still holding its Revision.
	if c.SweepInterval < time.Millisecond || c.SweepInterval > maxAnalysisSweepPeriod {
		return fmt.Errorf("invalid analysis worker sweep interval")
	}
	if c.MaxInputBytes < 1 || c.MaxInputBytes > maxAnalysisInputBytes ||
		c.MaxPayloadBytes < 1 || c.MaxPayloadBytes > maxAnalysisPayload {
		return fmt.Errorf("invalid analysis worker size limit")
	}
	if c.PrepareConcurrency < 1 || c.PrepareConcurrency > maxAnalysisPrepare ||
		c.SubmitConcurrency < 1 || c.SubmitConcurrency > maxAnalysisSubmit {
		return fmt.Errorf("invalid analysis worker concurrency")
	}

	return nil
}
