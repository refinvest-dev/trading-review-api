package importcreate_test

import (
	"net/http"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
)

// mustSendV2 checks that every create sent so far asked for the V2 pair.
func mustSendV2(t *testing.T, sent []sentCreate, want int) {
	t.Helper()
	if len(sent) != want {
		t.Fatal("creates", len(sent), want)
	}
	for _, create := range sent {
		if create.body["resultSchemaVersion"] != normalizationrun.ResultPinV2.SchemaVersion ||
			create.body["resultHashSpecificationVersion"] != normalizationrun.ResultPinV2.HashSpecificationVersion {
			t.Fatal("pair", create.body["resultSchemaVersion"], create.body["resultHashSpecificationVersion"])
		}
	}
}

// otherPairRows counts the dispatches that do not carry the Run's V2 pair.
const otherPairRows = `SELECT count(*) FROM trading_normalization_dispatches
WHERE (result_schema_version,result_hash_specification_version)
  <>('TRADING_NORMALIZATION_RESULT_V2','TRADING_NORMALIZATION_RESULT_HASH_V2')`

func TestAStoredV2RunGoesFromSubmissionToAcknowledgement(t *testing.T) {
	r := newResultV2Rig(t, nil)
	mustSendV2(t, r.compute.requests(), 1)
	r.mustReceive(t, true)

	got := r.received(t)
	if got.dispatch != "PUBLISHED" || got.session != "ACCEPTED" || got.staging != "" || got.items != 0 {
		t.Fatalf("%+v", got)
	}
	if rows, rebuilt, kept := storedSupplement(t, r); rows != 1 || rebuilt != kept {
		t.Fatal(rows, rebuilt, kept)
	}
	r.mustDeliver(t, true)
	if d := r.ack(t); d.status != "ACKNOWLEDGED" || d.disposition != "PERSISTED" {
		t.Fatalf("%+v", d)
	}
	r.mustHaveNoSpool(t)
}

func TestAnUnknownV2CreateIsSentAgainWithTheSameBodyAndPair(t *testing.T) {
	r := newDispatchRig(t)
	storeAsV2(t, r)
	r.compute.answer(func(w http.ResponseWriter, _ sentCreate) bool {
		w.WriteHeader(http.StatusBadGateway)
		return true
	})
	r.mustTick(t, true)
	r.compute.answer(nil)
	r.due(t)
	r.mustTick(t, true)

	sent := r.compute.requests()
	mustSendV2(t, sent, 2)
	if got := r.state(t); got.dispatch != "SUBMITTED" || sent[0].key != sent[1].key {
		t.Fatalf("%+v", got)
	}
}

func TestAV2JobRetryCreatesANewJobOfTheSamePair(t *testing.T) {
	r := newPollRig(t, storeAsV2)
	job := r.jobs.job(r.current(t).job)
	job.status, job.failure = "FAILED", "TEMPORARY_DEPENDENCY_FAILURE"
	r.next(t)
	var others int
	if err := r.pool.QueryRow(r.ctx, otherPairRows).Scan(&others); err != nil || others != 0 {
		t.Fatal("a retry dispatch of another pair", others, err)
	}
	r.due(t)
	r.mustTick(t, true)

	mustSendV2(t, r.compute.requests(), 2)
	if got := r.current(t); got.dispatch != "SUBMITTED" || got.dispatches != 2 {
		t.Fatalf("%+v", got)
	}
}
