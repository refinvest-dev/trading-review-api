package application

import (
	"context"
	"errors"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/port"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
)

const (
	// grantLifetime stays below the five minute Context maximum. Compute rejects a grant that expires more
	// than five minutes after its own database clock, so the margin absorbs a clock that runs ahead.
	grantLifetime = 4*time.Minute + 30*time.Second
	// maxAttemptTokenBytes is the width of the stored token.
	maxAttemptTokenBytes = 128
)

type Issuer struct {
	withTx port.GrantTx
	files  port.StoredFiles
	tokens GrantTokens
}

func NewIssuer(withTx port.GrantTx, files port.StoredFiles, tokens GrantTokens) (*Issuer, error) {
	if withTx == nil || files == nil || tokens == nil {
		return nil, inputgrant.ErrInvalidArgument
	}

	return &Issuer{withTx: withTx, files: files, tokens: tokens}, nil
}

// target is what a pair of grants reads.
type target struct {
	binding port.Binding
	files   map[string]port.File
}

// Execute looks at the files outside any transaction and records both grants only if the Run and its parents
// still allow them. Earlier grants stay usable.
func (i *Issuer) Execute(ctx context.Context, command inputgrant.IssueCommand) (inputgrant.Grants, error) {
	var none inputgrant.Grants
	if command.RunID <= 0 || command.DeletionGeneration < 0 || command.AttemptToken == "" ||
		len(command.AttemptToken) > maxAttemptTokenBytes || !utf8.ValidString(command.AttemptToken) {
		return none, inputgrant.ErrInvalidArgument
	}
	if command.DeletionGeneration != liveDeletionGeneration {
		return none, inputgrant.ErrNotIssuable
	}

	var found target
	err := i.withTx(ctx, func(ctx context.Context, store port.GrantStore, lock record.LockSource) error {
		var err error
		found, err = readTarget(ctx, store, lock, command)

		return err
	})
	if err != nil {
		return none, issueFailure(ctx, err)
	}

	for _, role := range roles {
		present, err := i.files.Present(ctx, found.files[role])
		if err != nil {
			return none, grantUnavailable(ctx)
		}
		if !present {
			return none, inputgrant.ErrInputMissing
		}
	}

	hashes, uris := map[string]string{}, map[string]string{}
	for _, role := range roles {
		if hashes[role], uris[role], err = i.tokens.Issue(); err != nil {
			return none, inputgrant.ErrUnavailable
		}
	}

	expires, err := i.record(ctx, command, found, hashes)
	if err != nil {
		return none, issueFailure(ctx, err)
	}

	grant := func(role, reference string) inputgrant.Grant {
		file := found.files[role]
		return inputgrant.Grant{
			CoreReferenceID: reference, MediaType: file.MediaType, ByteSize: file.ByteSize, SHA256: file.SHA256,
			AccessURI: uris[role],
		}
	}

	return inputgrant.Grants{
		LedgerRevisionContent:  grant(port.LedgerRole, found.binding.LedgerReferenceID),
		ReconciliationManifest: grant(port.ManifestRole, found.binding.ManifestReferenceID),
		ExpiresAt:              expires,
	}, nil
}

// record stores both grants in one transaction that checks everything again under the parent locks.
func (i *Issuer) record(ctx context.Context, command inputgrant.IssueCommand, checked target,
	hashes map[string]string,
) (time.Time, error) {
	var expires time.Time
	err := i.withTx(ctx, func(ctx context.Context, store port.GrantStore, lock record.LockSource) error {
		current, err := readTarget(ctx, store, lock, command)
		if err != nil {
			return err
		}
		now, err := store.Now(ctx)
		if err != nil {
			return err
		}
		expires = now.Add(grantLifetime).Truncate(time.Microsecond)

		for _, role := range roles {
			file := current.files[role]
			if file.SHA256 != checked.files[role].SHA256 || file.ByteSize != checked.files[role].ByteSize {
				return inputgrant.ErrNotIssuable
			}
			if err := store.InsertGrant(ctx, port.Grant{
				TokenHash: hashes[role], RunID: command.RunID, RevisionID: file.RevisionID, Role: role,
				SHA256: file.SHA256, AttemptToken: command.AttemptToken,
				DeletionGeneration: command.DeletionGeneration, CreatedAt: now, ExpiresAt: expires,
			}); err != nil {
				return err
			}
		}

		return nil
	})

	return expires, err
}

// readTarget locks the Run, checks that the command names the attempt of its sent create and reads its binding
// and both files.
func readTarget(ctx context.Context, store port.GrantStore, lock record.LockSource,
	command inputgrant.IssueCommand,
) (target, error) {
	run, err := lockGrantRun(ctx, store, lock, command.RunID)
	if err != nil {
		return target{}, err
	}
	token, sent, err := store.SentAttempt(ctx, run.ID)
	if err != nil {
		return target{}, err
	}
	if !sent || token != command.AttemptToken {
		return target{}, inputgrant.ErrNotIssuable
	}

	binding, bound, err := store.LoadBinding(ctx, run.ID)
	if err != nil {
		return target{}, err
	}
	if !bound {
		return target{}, inputgrant.ErrNotIssuable
	}

	files, err := loadFiles(ctx, store, run.RevisionID)
	if err != nil {
		return target{}, err
	}
	if slices.ContainsFunc(roles, func(role string) bool { return files[role].Role != role }) {
		return target{}, inputgrant.ErrNotIssuable
	}

	return target{binding: binding, files: files}, nil
}

func issueFailure(ctx context.Context, err error) error {
	if errors.Is(err, inputgrant.ErrNotIssuable) {
		return inputgrant.ErrNotIssuable
	}

	return grantUnavailable(ctx)
}
