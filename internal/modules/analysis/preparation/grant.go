package preparation

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/adapter/filestore"
	grantHTTP "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/adapter/http/inputgrant"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/port"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/granttoken"
)

const (
	maxDownloads = 64
	// grantKeyDomain separates the MAC key of these tokens from that of any other grant, even when one secret
	// is configured for both.
	grantKeyDomain = "refinvest/trading-analysis-input-grant/v1"
)

// GrantOptions are startup-validated inputs. The process that issues and the one that redeems must share the
// database, the root, the data key and the token secret.
type GrantOptions struct {
	Pool   *pgxpool.Pool
	Runner *database.Runner
	// BindSource is the Record capability that locks the Revision in the grant transactions.
	BindSource func(*database.Scope) record.LockSource
	// Root is the directory the preparation writes the input files to. Grants only read it.
	Root      string
	UnwrapDEK func(ctx context.Context, context, version string, wrapped []byte) ([]byte, error)
	// TokenSecret has at least 32 bytes. BaseURL is the https origin Compute uses to reach the API.
	TokenSecret []byte
	BaseURL     string
	// MaxConcurrent limits the downloads that hold a whole file in memory.
	MaxConcurrent int
	// RequestTimeout bounds one redemption and its response.
	RequestTimeout time.Duration
}

// Grants is the issuing capability and the handler for inputgrant.RedemptionPath.
type Grants struct {
	Issue      inputgrant.Issue
	Redemption http.Handler
	close      func()
}

// Close releases the input root. It does not wait for running calls.
func (g *Grants) Close() {
	if g != nil && g.close != nil {
		g.close()
	}
}

// NewGrants binds grant issuance and redemption. It mounts no route.
func NewGrants(o GrantOptions) (*Grants, error) {
	if o.Pool == nil || o.Runner == nil || o.BindSource == nil || len(o.TokenSecret) < sha256.Size ||
		o.MaxConcurrent <= 0 || o.MaxConcurrent > maxDownloads || o.RequestTimeout <= 0 {
		return nil, inputgrant.ErrInvalidArgument
	}

	mac := hmac.New(sha256.New, o.TokenSecret)
	mac.Write([]byte(grantKeyDomain))
	key := mac.Sum(nil)
	defer clear(key)
	tokens, err := granttoken.New(key, o.BaseURL, inputgrant.RedemptionPath)
	if err != nil {
		return nil, inputgrant.ErrInvalidArgument
	}
	files, err := filestore.OpenReader(o.Root, o.UnwrapDEK)
	if err != nil {
		return nil, inputgrant.ErrInvalidArgument
	}

	withTx := func(ctx context.Context, fn func(context.Context, port.GrantStore, record.LockSource) error) error {
		return o.Runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, store.New(o.Pool, scope), o.BindSource(scope))
		})
	}
	issuer, issuerErr := application.NewIssuer(withTx, files, tokens)
	redeemer, redeemerErr := application.NewRedeemer(withTx, files, tokens, o.MaxConcurrent)
	if issuerErr != nil || redeemerErr != nil {
		files.Close()
		return nil, inputgrant.ErrInvalidArgument
	}

	return &Grants{
		Issue:      issuer.Execute,
		Redemption: grantHTTP.New(redeemer.Execute, o.RequestTimeout),
		close:      files.Close,
	}, nil
}
