// Package normalization holds the Worker use cases of an admitted Normalization Run.
package normalization

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
)

// grantLifetime stays below the five minute Context maximum. Compute rejects a grant that expires more than five
// minutes after its own database clock, so the margin absorbs a Go clock that runs ahead.
const grantLifetime = 4*time.Minute + 30*time.Second

type GrantTokens interface {
	Issue() (hash, accessURI string, err error)
	VerifiedHash(token string) (string, bool)
}

// RunGrantRecording runs fn in one transaction and reports success only after commit.
type RunGrantRecording func(context.Context, func(context.Context, persistence.ArtifactGrantStore) error) error

type Issuer struct {
	sources persistence.ArtifactGrantReader
	objects storage.RawObjectReader
	tokens  GrantTokens
	record  RunGrantRecording
	now     func() time.Time
}

func NewIssuer(sources persistence.ArtifactGrantReader, objects storage.RawObjectReader, tokens GrantTokens,
	record RunGrantRecording, now func() time.Time,
) (*Issuer, error) {
	if sources == nil || objects == nil || tokens == nil || record == nil || now == nil {
		return nil, artifactgrant.ErrInvalidArgument
	}
	return &Issuer{sources: sources, objects: objects, tokens: tokens, record: record, now: now}, nil
}

// Execute checks the object outside any transaction, then records the grant only if the conditions still hold.
func (i *Issuer) Execute(ctx context.Context, command artifactgrant.IssueCommand) (artifactgrant.Grant, error) {
	var none artifactgrant.Grant
	binding, ok := grantBinding(command)
	if !ok {
		return none, artifactgrant.ErrInvalidArgument
	}

	source, found, err := i.sources.LoadGrantSource(ctx, binding)
	if err != nil {
		return none, unavailable(ctx)
	}
	if !found {
		return none, artifactgrant.ErrNotIssuable
	}
	if !i.now().Before(source.RawExpiresAt) {
		return none, artifactgrant.ErrSourceExpired
	}
	pinned := command.Artifact
	if source.Role != pinned.Role || source.SHA256 != pinned.SHA256 || source.ByteSize != pinned.ByteSize ||
		source.ContentType != pinned.ContentType {
		return none, artifactgrant.ErrIdentityConflict
	}
	exists, err := i.objects.Exists(ctx, source.ObjectKey)
	if err != nil {
		return none, unavailable(ctx)
	}
	if !exists {
		return none, artifactgrant.ErrSourceMissing
	}

	hash, accessURI, err := i.tokens.Issue()
	if err != nil {
		return none, artifactgrant.ErrUnavailable
	}
	created := i.now()
	expires := created.Add(grantLifetime)
	if source.RawExpiresAt.Before(expires) {
		expires = source.RawExpiresAt
	}
	record := persistence.ArtifactGrantRecord{Binding: binding, Source: source, TokenHash: hash, CreatedAt: created, ExpiresAt: expires}

	if err := i.record(ctx, func(ctx context.Context, store persistence.ArtifactGrantStore) error {
		return recordGrant(ctx, store, record)
	}); err != nil {
		if errors.Is(err, artifactgrant.ErrNotIssuable) {
			return none, artifactgrant.ErrNotIssuable
		}
		return none, unavailable(ctx)
	}

	return artifactgrant.Grant{Artifact: pinned, AccessURI: accessURI, ExpiresAt: expires}, nil
}

func recordGrant(ctx context.Context, store persistence.ArtifactGrantStore, record persistence.ArtifactGrantRecord) error {
	locked, err := store.LockGrantParents(ctx, record.Binding)
	if err != nil {
		return err
	}
	if !locked {
		return artifactgrant.ErrNotIssuable
	}
	inserted, err := store.InsertGrant(ctx, record)
	if err != nil {
		return err
	}
	if !inserted {
		return artifactgrant.ErrNotIssuable
	}
	return nil
}

func grantBinding(command artifactgrant.IssueCommand) (persistence.ArtifactGrantBinding, bool) {
	artifact := command.Artifact
	valid := canonicalUUID(command.DispatchID) && canonicalUUID(command.AttemptToken) && command.SessionID > 0 &&
		command.DeletionGeneration >= 0 && artifact.ID > 0 && artifact.Role != "" && len(artifact.SHA256) == 64 &&
		artifact.ByteSize > 0 && artifact.ContentType != ""
	return persistence.ArtifactGrantBinding{
		DispatchID: command.DispatchID, SessionID: command.SessionID, ArtifactID: artifact.ID,
		AttemptToken: command.AttemptToken, DeletionGeneration: command.DeletionGeneration,
	}, valid
}

func canonicalUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i, ch := range []byte(value) {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if ch != '-' {
				return false
			}
			continue
		}
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return false
		}
	}
	return true
}

func unavailable(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return artifactgrant.ErrUnavailable
}
