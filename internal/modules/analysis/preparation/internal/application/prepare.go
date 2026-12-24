// Package application makes the input files of an admitted Run and binds them to it (D8, D9 of the
// analysis Worker design).
//
// The order is: build both files in memory, write them under temporary names, commit the file rows and the
// binding in one transaction, then give the files their final names. A file therefore gets its final name
// only after the row holding its wrapped key is committed. A stop between the two leaves a binding whose
// files the next call rebuilds with the same key and the same bytes.
package application

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/analyticsinput"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/preparation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/port"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/revisionfiles"
)

var roles = []string{port.LedgerRole, port.ManifestRole}

// referenceGeneration names the byte rules of the input builder. A change of those bytes needs the next one.
const referenceGeneration = "v1"

type Dependencies struct {
	WithTx port.Tx
	Build  analyticsinput.Build
	Files  port.Files
	Guard  revisionfiles.Guard
}

type Service struct {
	dependencies Dependencies
	maxBytes     int64
	// slots bounds the preparations whose whole files are in memory.
	slots chan struct{}
}

func New(dependencies Dependencies, maxBytes int64, maxConcurrent int) (*Service, error) {
	d := dependencies
	if d.WithTx == nil || d.Build == nil || d.Files == nil || d.Guard.Write == nil || d.Guard.WhenIdle == nil ||
		maxBytes <= 0 || maxConcurrent <= 0 {
		return nil, contract.ErrUnavailable
	}

	return &Service{dependencies: d, maxBytes: maxBytes, slots: make(chan struct{}, maxConcurrent)}, nil
}

// state is what one transaction saw of the Run.
type state struct {
	run     domain.Run
	binding port.Binding
	bound   bool
	files   map[string]port.File
}

// decision ends a preparation without an error.
type decision struct{ result contract.Result }

func (decision) Error() string { return "analysis preparation decided" }

func obsolete() error { return decision{contract.Result{State: contract.Obsolete}} }

func failed(code string, retryable bool) error {
	return decision{contract.Result{
		State: contract.Failed, Failure: &contract.Failure{Code: code, Retryable: retryable},
	}}
}

// request is one preparation: under a claim of a waiting Run, or restoring the files of a bound one.
type request struct {
	claim     contract.Claim
	restoring bool
}

func (s *Service) Prepare(ctx context.Context, claim contract.Claim) (contract.Result, error) {
	if claim.RunID <= 0 || claim.Epoch < 0 || (claim.Epoch == 0) != (claim.Nonce == "") {
		return contract.Result{}, contract.ErrInvalidArgument
	}

	return s.decide(ctx, request{claim: claim})
}

func (s *Service) Restore(ctx context.Context, runID int64) (contract.Result, error) {
	if runID <= 0 {
		return contract.Result{}, contract.ErrInvalidArgument
	}

	return s.decide(ctx, request{claim: contract.Claim{RunID: runID}, restoring: true})
}

func (s *Service) decide(ctx context.Context, asked request) (contract.Result, error) {
	result, err := s.prepare(ctx, asked)
	var decided decision
	switch {
	case errors.As(err, &decided):
		return decided.result, nil
	case err != nil:
		return contract.Result{}, outward(ctx, err)
	}

	return result, nil
}

// outward keeps what the caller can act on and hides the rest.
func outward(ctx context.Context, err error) error {
	if cause := ctx.Err(); cause != nil {
		return cause
	}
	if errors.Is(err, contract.ErrOutcomeUnknown) {
		return contract.ErrOutcomeUnknown
	}

	return contract.ErrUnavailable
}

func (s *Service) prepare(ctx context.Context, asked request) (contract.Result, error) {
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return contract.Result{}, ctx.Err()
	}

	current, err := s.inspect(ctx, asked)
	if err != nil {
		return contract.Result{}, err
	}

	lease, err := s.dependencies.Guard.Write(ctx, current.run.RevisionID)
	if errors.Is(err, revisionfiles.ErrDeleted) {
		return contract.Result{}, obsolete()
	}
	if err != nil {
		return contract.Result{}, err
	}
	defer lease.Close()

	intact, err := s.intact(ctx, current.files)
	if err != nil {
		return contract.Result{}, err
	}
	if current.bound && len(intact) == len(roles) {
		return boundResult(current.binding, current.files), nil
	}

	built, err := s.build(ctx, current.run)
	if err != nil {
		return contract.Result{}, err
	}
	defer built.clear()

	return s.store(ctx, lease, asked.claim, current, built, intact)
}

// inspect checks, parents first, that the Run still needs its input and reads what is already stored.
func (s *Service) inspect(ctx context.Context, asked request) (state, error) {
	var out state
	err := s.withRun(ctx, asked, func(
		ctx context.Context, store port.Store, run domain.Run, source record.Source,
	) error {
		now, err := store.Now(ctx)
		if err != nil {
			return err
		}
		// The deadline is the last time new work may start. A restore starts none.
		if !asked.restoring && !now.Before(run.PreparationDeadline) {
			return failed(contract.CodeTemporaryDependency, true)
		}
		if !pinnedBy(run, source) {
			return failed(contract.CodeInternal, false)
		}
		if !source.InputAvailable {
			return failed(contract.CodeSchemaUnsupported, false)
		}

		out = state{run: run}
		if out.binding, out.bound, err = store.LoadBinding(ctx, run.ID); err != nil {
			return err
		}
		if asked.restoring && !out.bound {
			return obsolete()
		}
		out.files, err = loadFiles(ctx, store, run.RevisionID)

		return err
	})

	return out, err
}

// withRun runs fn in one transaction that holds the Account, Book and Session of the Run's Revision and then
// the Run. A Run or parent that no longer needs the files, or a claim that is no longer current, ends the
// preparation.
func (s *Service) withRun(ctx context.Context, asked request,
	fn func(context.Context, port.Store, domain.Run, record.Source) error,
) error {
	return s.dependencies.WithTx(ctx, func(ctx context.Context, store port.Store, lock record.LockSource) error {
		run, source, err := lockRun(ctx, store, lock, asked.claim.RunID)
		switch {
		case errors.Is(err, errRunGone), errors.Is(err, record.ErrNotFound), errors.Is(err, record.ErrDeleted):
			return obsolete()
		case errors.Is(err, record.ErrIntegrity):
			return failed(contract.CodeInternal, false)
		case err != nil:
			return err
		}
		if asked.restoring {
			if run.Status != domain.StatusPending && run.Status != domain.StatusRunning {
				return obsolete()
			}

			return fn(ctx, store, run, source)
		}
		if run.Status != domain.StatusPending {
			return obsolete()
		}
		claimed, err := store.Claimed(ctx, asked.claim)
		if err != nil {
			return err
		}
		if !claimed {
			return obsolete()
		}

		return fn(ctx, store, run, source)
	})
}

func loadFiles(ctx context.Context, store port.RunReader, revisionID string) (map[string]port.File, error) {
	listed, err := store.ListFiles(ctx, revisionID)
	if err != nil {
		return nil, err
	}
	files := make(map[string]port.File, len(listed))
	for _, file := range listed {
		files[file.Role] = file
	}

	return files, nil
}

// intact returns the roles whose stored file needs no writing.
func (s *Service) intact(ctx context.Context, files map[string]port.File) (map[string]bool, error) {
	out := map[string]bool{}
	for role, file := range files {
		ok, err := s.dependencies.Files.Intact(ctx, file)
		if err != nil {
			return nil, err
		}
		if ok {
			out[role] = true
		}
	}

	return out, nil
}

// built is both files and their identity, in memory until they are stored.
type built struct {
	result  analyticsinput.Result
	content map[string]*boundedBuffer
}

func (b built) clear() {
	for _, content := range b.content {
		content.clear()
	}
}

func (b built) artifact(role string) analyticsinput.Artifact {
	if role == port.LedgerRole {
		return b.result.LedgerRevisionContent
	}

	return b.result.ReconciliationManifest
}

func (s *Service) build(ctx context.Context, run domain.Run) (built, error) {
	ledger, manifest := &boundedBuffer{limit: s.maxBytes}, &boundedBuffer{limit: s.maxBytes}
	out := built{content: map[string]*boundedBuffer{port.LedgerRole: ledger, port.ManifestRole: manifest}}

	result, err := s.dependencies.Build(ctx, analyticsinput.Command{
		OwnerID:              strconv.FormatInt(run.OwnerID, 10),
		RevisionID:           run.RevisionID,
		LedgerReferenceID:    reference(run.RevisionID, port.LedgerRole),
		ManifestReferenceID:  reference(run.RevisionID, port.ManifestRole),
		AnalysisConfigJSON:   run.Config,
		TargetVersionSetJSON: run.VersionSet,
	}, ledger, manifest)
	if err != nil {
		out.clear()
		return built{}, buildFailure(err)
	}
	if result.LedgerContentHash != run.LedgerContentHash || result.ManifestHash != run.ManifestHash {
		out.clear()
		return built{}, failed(contract.CodeInternal, false)
	}
	out.result = result

	return out, nil
}

// reference is the coreReferenceId of a file. A Revision and role determine its bytes, so they name it.
func reference(revisionID, role string) string {
	return revisionID + ":" + role + ":" + referenceGeneration
}

// buildFailure maps the input builder to D9-5 and ADR-105. Anything else is temporary.
func buildFailure(err error) error {
	switch {
	case errors.Is(err, errTooLarge):
		return failed(contract.CodeInputTooLarge, false)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, analyticsinput.ErrNotFound):
		// The builder only misses a Revision that a parent no longer shows.
		return obsolete()
	case errors.Is(err, analyticsinput.ErrUnsupported):
		return failed(contract.CodeSchemaUnsupported, false)
	case errors.Is(err, analyticsinput.ErrEvidenceReference):
		return failed(contract.CodeEvidenceReference, false)
	case errors.Is(err, analyticsinput.ErrIntegrity), errors.Is(err, analyticsinput.ErrInvalidArgument):
		// The command comes from values pinned at admission, so a refusal of it is a stored or server fault.
		return failed(contract.CodeInternal, false)
	default:
		return err
	}
}

// matches fails when the built bytes differ from a stored file of the same role. The stored file is never
// overwritten: the builder is deterministic, so a difference means the source or the builder changed.
func matches(files map[string]port.File, made built) error {
	for _, role := range roles {
		file, stored := files[role]
		if !stored {
			continue
		}
		artifact := made.artifact(role)
		if file.ByteSize != artifact.ByteSize {
			return failed(contract.CodeContentLength, false)
		}
		if file.SHA256 != artifact.SHA256 || file.MediaType != artifact.MediaType {
			return failed(contract.CodeContentHash, false)
		}
	}

	return nil
}

// store writes what is missing and binds the Run, unless it is already bound.
func (s *Service) store(ctx context.Context, lease revisionfiles.Lease, claim contract.Claim, current state,
	made built, intact map[string]bool,
) (contract.Result, error) {
	if err := matches(current.files, made); err != nil {
		return contract.Result{}, err
	}
	// The files are the same, so another identity of a bound Run means its pinned values no longer agree.
	if current.bound && made.result.AnalysisInputHash != current.binding.AnalysisInputHash {
		return contract.Result{}, failed(contract.CodeInternal, false)
	}

	files, err := s.records(ctx, current, made)
	if err != nil {
		return contract.Result{}, err
	}

	// Temporary files come before the commit, so a full or failing disk leaves no binding.
	staged := map[string]port.Staged{}
	defer func() {
		for _, temporary := range staged {
			temporary.Discard()
		}
	}()
	for _, role := range roles {
		if intact[role] {
			continue
		}
		if err := writable(lease); err != nil {
			return contract.Result{}, err
		}
		temporary, err := s.stage(ctx, files[role], made)
		if err != nil {
			return contract.Result{}, err
		}
		staged[role] = temporary
	}

	binding, committed := current.binding, files
	if !current.bound {
		if err := writable(lease); err != nil {
			return contract.Result{}, err
		}
		if binding, committed, err = s.bind(ctx, claim, current.run, files, made); err != nil {
			return contract.Result{}, err
		}
	}

	for _, role := range roles {
		if err := s.publish(ctx, lease, files[role], committed[role], staged[role], made); err != nil {
			return contract.Result{}, err
		}
	}

	return boundResult(binding, committed), nil
}

// records is the row of each file: the stored one, or a new one with a fresh key.
func (s *Service) records(ctx context.Context, current state, made built) (map[string]port.File, error) {
	out := make(map[string]port.File, len(roles))
	for _, role := range roles {
		if file, stored := current.files[role]; stored {
			out[role] = file
			continue
		}

		version, wrapped, err := s.dependencies.Files.NewKey(ctx, current.run.RevisionID, role)
		if err != nil {
			return nil, err
		}
		artifact := made.artifact(role)
		out[role] = port.File{
			RevisionID: current.run.RevisionID, Role: role, MediaType: artifact.MediaType,
			ByteSize: artifact.ByteSize, SHA256: artifact.SHA256, KeyVersion: version, WrappedDEK: wrapped,
		}
	}

	return out, nil
}

func (s *Service) stage(ctx context.Context, file port.File, made built) (port.Staged, error) {
	temporary, err := s.dependencies.Files.Stage(ctx, file, made.content[file.Role].data)
	if errors.Is(err, port.ErrConflict) {
		return nil, failed(contract.CodeContentHash, false)
	}

	return temporary, err
}

// bind commits the file rows and the binding of the Run, after checking the Run, its parents and the claim
// again. It returns the committed rows, which hold another key when a concurrent writer stored the Revision
// first.
func (s *Service) bind(ctx context.Context, claim contract.Claim, expected domain.Run, files map[string]port.File,
	made built,
) (port.Binding, map[string]port.File, error) {
	binding := port.Binding{
		RunID:               expected.ID,
		ClaimEpoch:          claim.Epoch,
		RevisionID:          expected.RevisionID,
		LedgerReferenceID:   made.result.LedgerRevisionContent.CoreReferenceID,
		ManifestReferenceID: made.result.ReconciliationManifest.CoreReferenceID,
		InputIdentityJSON:   made.result.InputIdentityJSON,
		AnalysisInputHash:   made.result.AnalysisInputHash,
		CapabilitySnapshot:  slices.Clone(made.result.CapabilitySnapshot),
	}

	var committed map[string]port.File
	err := s.withRun(ctx, request{claim: claim}, func(
		ctx context.Context, store port.Store, run domain.Run, _ record.Source,
	) error {
		now, err := store.Now(ctx)
		if err != nil {
			return err
		}
		for _, role := range roles {
			if err := store.InsertFile(ctx, files[role], now); err != nil {
				return err
			}
		}
		if committed, err = loadFiles(ctx, store, run.RevisionID); err != nil {
			return err
		}
		if len(committed) != len(roles) {
			return contract.ErrUnavailable
		}
		if err := matches(committed, made); err != nil {
			return err
		}

		inserted, err := store.InsertBinding(ctx, binding, now)
		if err != nil {
			return err
		}
		if inserted {
			return store.UpdateRun(ctx, run.InputBound(now))
		}

		// A concurrent call bound this Run first; its pinned values give the same identity.
		existing, found, err := store.LoadBinding(ctx, run.ID)
		if err != nil {
			return err
		}
		if !found || existing.AnalysisInputHash != binding.AnalysisInputHash {
			return failed(contract.CodeInternal, false)
		}
		binding = existing

		return nil
	})

	return binding, committed, err
}

// publish gives a committed file its final name. staged was written with the key of prepared.
func (s *Service) publish(ctx context.Context, lease revisionfiles.Lease, prepared, committed port.File,
	staged port.Staged, made built,
) error {
	if staged == nil {
		return nil
	}
	if !slices.Equal(prepared.WrappedDEK, committed.WrappedDEK) {
		// Another writer's key was committed, so this temporary file cannot be read with it.
		staged.Discard()
		intact, err := s.dependencies.Files.Intact(ctx, committed)
		if err != nil || intact {
			return err
		}
		if staged, err = s.stage(ctx, committed, made); err != nil {
			return err
		}
		defer staged.Discard()
	}

	if err := writable(lease); err != nil {
		return err
	}

	return staged.Publish(ctx)
}

// writable ends the preparation once a deletion marked the Revision: nothing more of it is written, and the
// deferred cleanup removes the temporary files of this call.
func writable(lease revisionfiles.Lease) error {
	err := lease.Check()
	if errors.Is(err, revisionfiles.ErrDeleted) {
		return obsolete()
	}

	return err
}

func boundResult(binding port.Binding, files map[string]port.File) contract.Result {
	artifact := func(role, reference string) analyticsinput.Artifact {
		file := files[role]
		return analyticsinput.Artifact{
			CoreReferenceID: reference, MediaType: file.MediaType, ByteSize: file.ByteSize, SHA256: file.SHA256,
		}
	}

	return contract.Result{State: contract.Bound, Input: &contract.Input{
		RunID:                  binding.RunID,
		RevisionID:             binding.RevisionID,
		AnalysisInputHash:      binding.AnalysisInputHash,
		InputIdentityJSON:      slices.Clone(binding.InputIdentityJSON),
		CapabilitySnapshot:     slices.Clone(binding.CapabilitySnapshot),
		LedgerRevisionContent:  artifact(port.LedgerRole, binding.LedgerReferenceID),
		ReconciliationManifest: artifact(port.ManifestRole, binding.ManifestReferenceID),
	}}
}
