// Package application holds the Worker use cases of an admitted Normalization Run.
package application

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/port"
)

// grantLifetime stays below the five minute Context maximum. Compute rejects a grant that expires more than five
// minutes after its own database clock, so the margin absorbs a Go clock that runs ahead.
const grantLifetime = 4*time.Minute + 30*time.Second

type GrantTokens interface {
	Issue() (hash, accessURI string, err error)
	VerifiedHash(token string) (string, bool)
}

// RunGrantRecording runs fn in one transaction and reports success only after commit.
type RunGrantRecording func(context.Context, func(context.Context, port.ArtifactGrantStore) error) error

type Issuer struct {
	sources port.ArtifactGrantReader
	objects storage.RawObjectReader
	tokens  GrantTokens
	record  RunGrantRecording
	now     func() time.Time
}

func NewIssuer(sources port.ArtifactGrantReader, objects storage.RawObjectReader, tokens GrantTokens,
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

	source, err := i.findSource(ctx, binding, command.Artifact)
	if err != nil {
		return none, err
	}
	hash, accessURI, err := i.tokens.Issue()
	if err != nil {
		return none, artifactgrant.ErrUnavailable
	}
	record := newGrantRecord(binding, source, hash, i.now())
	if err := i.save(ctx, record); err != nil {
		return none, err
	}

	return artifactgrant.Grant{Artifact: command.Artifact, AccessURI: accessURI, ExpiresAt: record.ExpiresAt}, nil
}

// findSource returns the stored artifact of the binding. Expiry is reported before another identity.
func (i *Issuer) findSource(ctx context.Context, binding port.ArtifactGrantBinding, pinned artifactgrant.Artifact) (
	port.ArtifactGrantSource, error,
) {
	var none port.ArtifactGrantSource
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

	return source, nil
}

// newGrantRecord ends the grant with the raw artifact if that expires first.
func newGrantRecord(binding port.ArtifactGrantBinding, source port.ArtifactGrantSource, tokenHash string,
	created time.Time,
) port.ArtifactGrantRecord {
	expires := created.Add(grantLifetime)
	if source.RawExpiresAt.Before(expires) {
		expires = source.RawExpiresAt
	}

	return port.ArtifactGrantRecord{
		Binding: binding, Source: source, TokenHash: tokenHash, CreatedAt: created, ExpiresAt: expires,
	}
}

func (i *Issuer) save(ctx context.Context, record port.ArtifactGrantRecord) error {
	err := i.record(ctx, func(ctx context.Context, store port.ArtifactGrantStore) error {
		return recordGrant(ctx, store, record)
	})
	switch {
	case errors.Is(err, artifactgrant.ErrNotIssuable):
		return artifactgrant.ErrNotIssuable
	case err != nil:
		return unavailable(ctx)
	}

	return nil
}

func recordGrant(ctx context.Context, store port.ArtifactGrantStore, record port.ArtifactGrantRecord) error {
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

func grantBinding(command artifactgrant.IssueCommand) (port.ArtifactGrantBinding, bool) {
	artifact := command.Artifact
	valid := canonicalUUID(command.DispatchID) && canonicalUUID(command.AttemptToken) && command.SessionID > 0 &&
		command.DeletionGeneration >= 0 && artifact.ID > 0 && artifact.Role != "" && len(artifact.SHA256) == 64 &&
		artifact.ByteSize > 0 && artifact.ContentType != ""
	return port.ArtifactGrantBinding{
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
