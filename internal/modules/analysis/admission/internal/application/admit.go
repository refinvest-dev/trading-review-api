// Package application admits Analysis Runs (ADR-102).
package application

import (
	"bytes"
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/admission/internal/port"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
)

// maxTimezoneDatabaseVersion bounds the deployment value that is pinned into configs.
const maxTimezoneDatabaseVersion = 200

// Settings is what the deployment approves for new Runs.
type Settings struct {
	// VersionSet is the one approved analyticsVersionSet, the whole catalog.
	VersionSet              []byte
	TimezoneDatabaseVersion string
	// PreparationTimeout bounds the time until Compute confirms the job; it is pinned on the Run.
	PreparationTimeout time.Duration
	// MaxTrades is the most trades a new Run may have in its period (ADR-107). It has no default.
	MaxTrades int64
}

type Dependencies struct {
	WithTx    port.Tx
	NextRunID func(context.Context) (int64, error)
	Now       func() time.Time
}

type Service struct {
	Dependencies
	current          domain.VersionSet
	currentCanonical []byte
	timezoneDatabase string
	preparation      time.Duration
	maxTrades        int64
}

var ErrSettings = errors.New("invalid analysis admission settings")

// New registers the approved set. A set whose declared hash is not the computed one is refused rather
// than corrected.
func New(deps Dependencies, settings Settings) (*Service, error) {
	current, err := domain.ParseVersionSet(settings.VersionSet)
	if err != nil {
		return nil, ErrSettings
	}
	computed, err := current.ComputedHash()
	if err != nil || computed != current.DeclaredHash() {
		return nil, ErrSettings
	}
	canonical, err := current.CanonicalJSON()
	if err != nil {
		return nil, ErrSettings
	}

	version := settings.TimezoneDatabaseVersion
	if deps.WithTx == nil || deps.NextRunID == nil || deps.Now == nil || version == "" ||
		len(version) > maxTimezoneDatabaseVersion || settings.PreparationTimeout <= 0 ||
		settings.MaxTrades <= 0 {
		return nil, ErrSettings
	}

	return &Service{
		Dependencies:     deps,
		current:          current,
		currentCanonical: canonical,
		timezoneDatabase: version,
		preparation:      settings.PreparationTimeout,
		maxTrades:        settings.MaxTrades,
	}, nil
}

// request is a command whose form was checked.
type request struct {
	ownerID, memberRevision int64
	revisionID, key         string
	// versionSet is the canonical stated set; nil when it was omitted.
	versionSet []byte
	configJSON []byte
	// config has the omitted timezoneDatabaseVersion filled with the current one.
	config  domain.Config
	publish bool
}

func (s *Service) Admit(ctx context.Context, cmd contract.Command) (contract.Run, error) {
	req, err := s.parse(cmd)
	if err != nil {
		return contract.Run{}, err
	}

	// The ID is issued outside the transaction. A request that creates no Run leaves a gap.
	id, err := s.NextRunID(ctx)
	if err != nil || id <= 0 {
		if cause := ctx.Err(); cause != nil {
			return contract.Run{}, cause
		}
		return contract.Run{}, contract.ErrUnavailable
	}

	var run domain.Run
	var result *domain.PublishedResult
	err = s.WithTx(ctx, func(ctx context.Context, store port.Store, from port.Source) error {
		run, err = s.admit(ctx, store, from, req, id)
		if err != nil {
			return err
		}
		result, err = publishedResult(ctx, store, run)
		return err
	})
	if err != nil {
		return contract.Run{}, err
	}

	return view(run, result), nil
}

func (s *Service) parse(cmd contract.Command) (request, error) {
	if cmd.OwnerID <= 0 || cmd.RevisionID == "" {
		return request{}, contract.ErrInvalidArgument
	}
	if cmd.MemberRevision <= 0 {
		return request{}, contract.ErrAuthorityUnavailable
	}
	if !idempotency.ValidKey(cmd.Key) {
		return request{}, contract.ErrInvalidKey
	}

	req := request{
		ownerID: cmd.OwnerID, memberRevision: cmd.MemberRevision, revisionID: cmd.RevisionID, key: cmd.Key,
		configJSON: bytes.Clone(cmd.AnalysisConfig),
		publish:    cmd.PublishAsLatest == nil || *cmd.PublishAsLatest,
	}
	if len(cmd.VersionSet) != 0 {
		stated, err := domain.ParseVersionSet(cmd.VersionSet)
		if err != nil {
			return request{}, contract.ErrInvalidArgument
		}
		if req.versionSet, err = stated.CanonicalJSON(); err != nil {
			return request{}, contract.ErrInvalidArgument
		}
	}

	config, err := domain.ParseRequestedConfig(req.configJSON, s.timezoneDatabase)
	// A config that does not follow the public schema is a malformed request, not a config with a bad value.
	if errors.Is(err, domain.ErrRequestSchema) {
		return request{}, contract.ErrInvalidArgument
	}
	if err != nil {
		return request{}, contract.ErrInvalidConfig
	}
	req.config = config

	return req, nil
}

// admit follows the order of ADR-102: current authority, the owner and deletion state of the source,
// the key, the existing Run and only then the conditions of a new one.
func (s *Service) admit(
	ctx context.Context, store port.Store, from port.Source, req request, id int64,
) (domain.Run, error) {
	if err := store.LockMember(ctx, req.ownerID, req.memberRevision); err != nil {
		return domain.Run{}, err
	}
	source, err := from.Lock(ctx, req.ownerID, req.revisionID)
	if err != nil {
		return domain.Run{}, sourceError(err)
	}

	bound, err := store.ClaimKey(ctx, req.ownerID, req.key)
	if err != nil {
		return domain.Run{}, err
	}
	if bound != 0 {
		return replay(ctx, store, req, bound)
	}

	return s.admitNewKey(ctx, store, from, source, req, id)
}

// replay compares the request with what the Run pinned. Nothing is selected again, so an omitted value
// stands for the pinned one.
func replay(ctx context.Context, store port.Store, req request, runID int64) (domain.Run, error) {
	run, err := load(ctx, store, req.ownerID, runID)
	if err != nil {
		return domain.Run{}, err
	}

	pinned, err := domain.ParseConfig(run.Config)
	if err != nil {
		return domain.Run{}, contract.ErrIntegrity
	}
	config, err := domain.ParseRequestedConfig(req.configJSON, pinned.TimezoneDatabaseVersion())
	if err != nil {
		return domain.Run{}, contract.ErrInvalidConfig
	}

	same := run.RevisionID == req.revisionID &&
		(req.versionSet == nil || bytes.Equal(req.versionSet, run.VersionSet)) &&
		config.Hash() == run.ConfigHash &&
		req.publish == run.PublishAsLatest
	if !same {
		return domain.Run{}, contract.ErrPayloadConflict
	}

	return run, nil
}

func (s *Service) admitNewKey(
	ctx context.Context, store port.Store, from port.Source, source record.Source, req request, id int64,
) (domain.Run, error) {
	if req.versionSet != nil && !bytes.Equal(req.versionSet, s.currentCanonical) {
		return domain.Run{}, contract.ErrVersionUnavailable
	}
	if req.config.TimezoneDatabaseVersion() != s.timezoneDatabase {
		return domain.Run{}, contract.ErrInvalidConfig
	}

	// New checked that the declared hash of the approved set is its analyticsVersionSetHash.
	logicalKey, err := domain.LogicalKey(req.ownerID, source.RevisionID, s.current.DeclaredHash(), req.config.Hash())
	if err != nil {
		return domain.Run{}, contract.ErrIntegrity
	}

	existing, found, err := store.LoadLive(ctx, logicalKey)
	if err != nil {
		return domain.Run{}, err
	}
	if found {
		return join(ctx, store, existing, req)
	}

	if !source.InputAvailable {
		return domain.Run{}, contract.ErrInputUnavailable
	}
	if err := s.limitTrades(ctx, from.CountTrades, source.RevisionID, req.config); err != nil {
		return domain.Run{}, err
	}

	return s.create(ctx, store, source, req, id, logicalKey)
}

// join binds a new key to the Run that is in progress or completed.
func join(ctx context.Context, store port.Store, run domain.Run, req request) (domain.Run, error) {
	if run.Validate() != nil || run.OwnerID != req.ownerID {
		return domain.Run{}, contract.ErrIntegrity
	}
	if run.PublishAsLatest != req.publish {
		return domain.Run{}, contract.ErrStateConflict
	}

	return run, store.BindKey(ctx, req.ownerID, req.key, run.ID)
}

// limitTrades refuses a period whose result might not fit the size Compute may deliver. Nothing is left out to fit.
func (s *Service) limitTrades(
	ctx context.Context, countTrades record.CountTrades, revisionID string, config domain.Config,
) error {
	start, end := config.Period()
	count, err := countTrades(ctx, revisionID, record.Period{StartInclusive: start, EndExclusive: end})
	if err != nil {
		return err
	}
	if count > s.maxTrades {
		return contract.TooManyTrades{Count: count, Limit: s.maxTrades}
	}

	return nil
}

func (s *Service) create(
	ctx context.Context, store port.Store, source record.Source, req request, id int64, logicalKey string,
) (domain.Run, error) {
	retryOf, err := store.LatestFailedID(ctx, logicalKey)
	if err != nil {
		return domain.Run{}, err
	}

	// The clock is read after every lock, so a Run admitted later is never dated earlier by the wait.
	run, err := domain.NewRun(domain.RunParams{
		ID:                        id,
		OwnerID:                   req.ownerID,
		BookID:                    source.BookID,
		SessionID:                 source.SessionID,
		RevisionID:                source.RevisionID,
		LedgerContentHash:         source.LedgerContentHash,
		ManifestHash:              source.ManifestHash,
		QualityStatus:             source.QualityStatus,
		VersionSet:                s.current,
		Config:                    req.config,
		PublishAsLatest:           req.publish,
		SessionDeletionGeneration: source.SessionDeletionGeneration,
		BookDeletionGeneration:    source.BookDeletionGeneration,
		RetryOfRunID:              retryOf,
		PreparationTimeout:        s.preparation,
	}, s.Now())
	if err != nil {
		return domain.Run{}, contract.ErrIntegrity
	}

	if err := store.Insert(ctx, run); err != nil {
		return domain.Run{}, err
	}

	return run, store.BindKey(ctx, req.ownerID, req.key, run.ID)
}

func load(ctx context.Context, store port.Store, ownerID, runID int64) (domain.Run, error) {
	run, err := store.LoadByID(ctx, ownerID, runID)
	if err != nil {
		return domain.Run{}, err
	}
	if run.Validate() != nil {
		return domain.Run{}, contract.ErrIntegrity
	}

	return run, nil
}

// publishedResult is nil for a Run that is not COMPLETED. A COMPLETED Run without a result is a fault, and the
// transaction then keeps nothing of the request.
func publishedResult(ctx context.Context, store port.Store, run domain.Run) (*domain.PublishedResult, error) {
	if run.Status != domain.StatusCompleted {
		return nil, nil
	}
	result, found, err := store.LoadPublishedResult(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	if !found || result.Validate() != nil {
		return nil, contract.ErrIntegrity
	}

	return &result, nil
}

func sourceError(err error) error {
	switch {
	case errors.Is(err, record.ErrNotFound):
		return contract.ErrNotFound
	case errors.Is(err, record.ErrDeleted):
		return contract.ErrDeleted
	case errors.Is(err, record.ErrIntegrity):
		return contract.ErrIntegrity
	default:
		return err
	}
}

func view(run domain.Run, result *domain.PublishedResult) contract.Run {
	out := contract.Run{
		ID:                 run.ID,
		BookID:             run.BookID,
		RevisionID:         run.RevisionID,
		Status:             run.Status,
		ProgressStage:      run.ProgressStage,
		VersionSet:         bytes.Clone(run.VersionSet),
		AnalysisConfig:     bytes.Clone(run.Config),
		AnalysisConfigHash: run.ConfigHash,
		QualityStatus:      run.QualityStatus,
		CreatedAt:          run.CreatedAt,
		UpdatedAt:          run.UpdatedAt,
		CompletedAt:        run.CompletedAt,
	}
	if run.Failure != nil {
		out.Failure = &contract.Failure{Code: run.Failure.Code, Retryable: run.Failure.Retryable}
	}
	if result != nil {
		out.Result = &contract.Result{
			ID: result.ID, ResultHash: result.ResultHash, EvidenceHash: result.EvidenceHash,
		}
	}

	return out
}
