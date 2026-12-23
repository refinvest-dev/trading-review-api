// Package ownerhttp assembles the internal HTTP handler of the three ADR-102 operations. It mounts
// no route: the caller decides whether and where to serve it (ADR-0008).
package ownerhttp

import "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/ownerhttp/internal/adapter/http/analysisrun"

type (
	Options = analysisrun.Options
	Handler = analysisrun.Handler
)

// New prepares the handler of the operations whose use case and admission are both given. Matches
// lets the caller select it among other handlers.
func New(options Options) (*Handler, error) {
	return analysisrun.New(options)
}
