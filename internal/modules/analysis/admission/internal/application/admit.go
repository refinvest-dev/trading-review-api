// Package application admits Analysis Runs (ADR-102).
package application

import (
	"bytes"
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/admission/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/admission/internal/port"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	shared "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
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
}

type Dependencies struct {
	WithTx    port.Tx
	NextRunID func(context.Context) (int64, error)
	Now       func() time.Time
}

type Service struct {
	Dependencies
	current          shared.VersionSet
	currentCanonical []byte
	timezoneDatabase string
	preparation      time.Duration
}

var ErrSettings = errors.New("invalid analysis admission settings")

// New registers the approved set. A set whose declared hash is not the computed one is refused rather
// than corrected.
func New(deps Dependencies, settings Settings) (*Service, error) {
	current, err := shared.ParseVersionSet(settings.VersionSet)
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
		len(version) > maxTimezoneDatabaseVersion || settings.PreparationTimeout <= 0 {
		return nil, ErrSettings
	}

	return &Service{
		Dependencies:     deps,
		current:          current,
		currentCanonical: canonical,
		timezoneDatabase: version,
		preparation:      settings.PreparationTimeout,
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
	config  shared.Config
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
	err = s.WithTx(ctx, func(ctx context.Context, store port.Store, lockSource record.LockSource) error {
		run, err = s.admit(ctx, store, lockSource, req, id)
		return err
	})
	if err != nil {
		return contract.Run{}, err
	}

	return view(run), nil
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
		stated, err := shared.ParseVersionSet(cmd.VersionSet)
		if err != nil {
			return request{}, contract.ErrInvalidArgument
		}
		if req.versionSet, err = stated.CanonicalJSON(); err != nil {
			return request{}, contract.ErrInvalidArgument
		}
	}

	config, err := shared.ParseRequestedConfig(req.configJSON, s.timezoneDatabase)
	// The public schema owns the notation of a period end, so its fault is a malformed request.
	if errors.Is(err, shared.ErrRequestNotation) {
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
	ctx context.Context, store port.Store, lockSource record.LockSource, req request, id int64,
) (domain.Run, error) {
	if err := store.LockMember(ctx, req.ownerID, req.memberRevision); err != nil {
		return domain.Run{}, err
	}
	source, err := lockSource(ctx, req.ownerID, req.revisionID)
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

	return s.admitNewKey(ctx, store, source, req, id)
}

// replay compares the request with what the Run pinned. Nothing is selected again, so an omitted value
// stands for the pinned one.
func replay(ctx context.Context, store port.Store, req request, runID int64) (domain.Run, error) {
	run, err := load(ctx, store, req.ownerID, runID)
	if err != nil {
		return domain.Run{}, err
	}

	pinned, err := shared.ParseConfig(run.Config)
	if err != nil {
		return domain.Run{}, contract.ErrIntegrity
	}
	config, err := shared.ParseRequestedConfig(req.configJSON, pinned.TimezoneDatabaseVersion())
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
	ctx context.Context, store port.Store, source record.Source, req request, id int64,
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

func (s *Service) create(
	ctx context.Context, store port.Store, source record.Source, req request, id int64, logicalKey string,
) (domain.Run, error) {
	if !source.InputAvailable {
		return domain.Run{}, contract.ErrInputUnavailable
	}
	retryOf, err := store.LatestFailedID(ctx, logicalKey)
	if err != nil {
		return domain.Run{}, err
	}

	// The clock is read after every lock, so a Run admitted later is never dated earlier by the wait.
	run, err := domain.New(domain.NewParams{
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

func view(run domain.Run) contract.Run {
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

	return out
}
