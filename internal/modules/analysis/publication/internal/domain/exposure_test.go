package domain

import (
	"encoding/json"
	"strings"
	"testing"

	analysis "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

func TestVerifyChecksTheBaselineGroups(t *testing.T) {
	const groupID = "instrument-a:LONG:USDT"
	number := func(text string) json.Number { return json.Number(text) }
	pairAt := func(d *delivery, i int) map[string]any { return d.exposure()["pairs"].([]any)[i].(map[string]any) }
	groupOf := func(instrument string, episodes ...any) map[string]any {
		return map[string]any{"baselineGroupId": instrument + ":LONG:USDT", "instrumentId": instrument,
			"direction": "LONG", "currency": "USDT", "episodeIds": episodes}
	}
	add := func(d *delivery, group map[string]any) {
		d.exposure()["baselineGroups"] = append(d.exposure()["baselineGroups"].([]any), group)
	}
	episodes := func(d *delivery) []any { return d.group()["episodeIds"].([]any) }

	for _, tc := range []struct {
		name   string
		change func(*delivery)
		want   string
	}{
		{"no groups", func(d *delivery) { delete(d.exposure(), "baselineGroups") }, CodeSchema},
		{"unknown group property", func(d *delivery) { d.group()["x"] = "x" }, CodeSchema},
		{"group ID unlike its parts", func(d *delivery) { d.group()["currency"] = "USDC" }, CodeSchema},
		{"unknown direction", func(d *delivery) {
			d.group()["direction"], d.group()["baselineGroupId"] = "BOTH", "instrument-a:BOTH:USDT"
		}, CodeSchema},
		{"empty group", func(d *delivery) { d.group()["episodeIds"] = []any{} }, CodeSchema},
		{"repeated episode", func(d *delivery) { episodes(d)[1] = episodes(d)[0] }, CodeSchema},
		{"count without a group", func(d *delivery) { d.pair()["baselineGroupId"] = nil }, CodeSchema},
		{"group without a count", func(d *delivery) { d.pair()["baselineEpisodeCount"] = number("0") }, CodeSchema},
		{"list of V1", func(d *delivery) { d.pair()["baselineEpisodeIds"] = []any{} }, CodeSchema},
		{"candidate after the window", func(d *delivery) {
			d.item(fieldRelations, 0)["candidates"].([]any)[0].(map[string]any)["role"] = "AFTER_WINDOW"
		}, CodeSchema},
		{"unsorted groups", func(d *delivery) { add(d, groupOf("instrument-0", "loss-1")) }, CodePayloadParse},
		{"repeated group", func(d *delivery) { add(d, d.group()) }, CodePayloadParse},
		{"pair count", func(d *delivery) { d.exposure()["pairCount"] = number("4") }, CodeCount},

		{"unknown group", func(d *delivery) { d.pair()["baselineGroupId"] = "instrument-b:LONG:USDT" }, CodeEvidenceReference},
		{"other currency", func(d *delivery) { d.pair()["currency"] = "USDC" }, CodeEvidenceReference},
		{"other instrument than the entry", func(d *delivery) {
			d.references.Units["entry-1"] = UnitFacts{InstrumentID: "instrument-b", Direction: "LONG"}
		}, CodeEvidenceReference},
		{"other direction than the entry", func(d *delivery) {
			d.references.Units["entry-1"] = UnitFacts{InstrumentID: "instrument-a", Direction: "SHORT"}
		}, CodeEvidenceReference},
		{"more than the group", func(d *delivery) { pairAt(d, 1)["baselineEpisodeCount"] = number("6") }, CodeEvidenceReference},
		{"unused episode", func(d *delivery) { pairAt(d, 1)["baselineEpisodeCount"] = number("4") }, CodeEvidenceReference},
		{"unused group", func(d *delivery) { add(d, groupOf("instrument-b", "loss-1")) }, CodeEvidenceReference},
		{"unknown episode", func(d *delivery) { episodes(d)[0] = "nowhere" }, CodeEvidenceReference},
		// entry-3 is a known unit that is no prior baseline.
		{"episode without a membership", func(d *delivery) { episodes(d)[0] = "entry-3" }, CodeEvidenceReference},
		{"one more episode without a membership", func(d *delivery) {
			d.group()["episodeIds"] = append(episodes(d), "entry-3")
			pairAt(d, 1)["baselineEpisodeCount"] = number("6")
		}, CodeEvidenceReference},
		{"membership without an episode", func(d *delivery) {
			d.group()["episodeIds"] = episodes(d)[:4]
			pairAt(d, 1)["baselineEpisodeCount"] = number("4")
		}, CodeEvidenceReference},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := delivered(t)
			if d.group()["baselineGroupId"] != groupID || len(episodes(d)) != 5 {
				t.Fatal("the vector has another group")
			}
			tc.change(d)
			d.reseal(t)
			if _, err := d.verify(t, d.bytes(t)); RejectionCode(err) != tc.want {
				t.Fatalf("%v, want %s", err, tc.want)
			}
		})
	}
}

// The order of the episodes is the producer's: another one has another hash but breaks no rule.
func TestVerifyTakesTheEpisodesOfAGroupInAnyOrder(t *testing.T) {
	d := delivered(t)
	episodes := d.group()["episodeIds"].([]any)
	episodes[0], episodes[4] = episodes[4], episodes[0]
	if _, err := d.verify(t, d.bytes(t)); RejectionCode(err) != CodeSectionHash {
		t.Fatalf("a changed order under the old hash = %v", err)
	}
	d.reseal(t)
	if _, err := d.verify(t, d.bytes(t)); err != nil {
		t.Fatal(err)
	}
}

// The pairs are in the order of their IDs, so the longest baseline can come first.
func TestVerifyTakesTheLongestBaselineFromAnyPair(t *testing.T) {
	d := delivered(t)
	pairs := d.exposure()["pairs"].([]any)
	first, second := pairs[0].(map[string]any), pairs[1].(map[string]any)
	first["baselineEpisodeCount"], second["baselineEpisodeCount"] =
		second["baselineEpisodeCount"], first["baselineEpisodeCount"]
	d.reseal(t)
	if _, err := d.verify(t, d.bytes(t)); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyRefusesResultV1(t *testing.T) {
	v1 := func(t *testing.T) *delivery {
		return deliveredVector(t, "testdata/result-integrity-v1.json", vectorResultHashV1)
	}
	for name, d := range map[string]*delivery{
		"as it is": v1(t),
		"under the names of V2": func() *delivery {
			d := v1(t)
			manifest := d.root["resultDigestManifest"].(map[string]any)
			for _, root := range []map[string]any{d.root, manifest} {
				root["resultSchemaVersion"] = analysis.ResultSchemaVersion
				root["resultHashSpecificationVersion"] = analysis.ResultHashSpecification
			}
			d.reseal(t)
			return d
		}(),
		"mixed pair": func() *delivery {
			d := delivered(t)
			d.root["resultHashSpecificationVersion"] = "TRADING_ANALYTICS_RESULT_HASH_V1"
			return d
		}(),
		"digest of V1": func() *delivery {
			d := delivered(t)
			d.root["sectionDigests"].([]any)[0].(map[string]any)["hashSpecificationVersion"] =
				"TRADING_ANALYTICS_RESULT_HASH_V1"
			return d
		}(),
	} {
		if _, err := d.verify(t, d.bytes(t)); RejectionCode(err) != CodeSchema {
			t.Errorf("%s = %v", name, err)
		}
	}
}

// What the public values leave out does not change what is hashed or what else is shown.
func TestExposureProjectionKeepsEveryOtherValue(t *testing.T) {
	d := delivered(t)
	verified, err := d.verify(t, d.bytes(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, metric := range verified.Metrics {
		var stored struct {
			Values map[string]json.RawMessage `json:"values"`
		}
		if err := json.Unmarshal([]byte(metric.JSON), &stored); err != nil {
			t.Fatal(err)
		}
		if metric.ID != metricExposure {
			continue
		}
		if len(stored.Values) != len(d.exposure())-2 || string(stored.Values["pairCount"]) != "3" ||
			!strings.Contains(string(stored.Values["absoluteDeltaByCurrency"]), `"USDT"`) {
			t.Fatalf("values = %s", metric.JSON)
		}
		return
	}
	t.Fatal("no exposure metric")
}

// The stored pairs are those of the payload in its order, without the name of a group that is not public.
func TestVerifyTakesThePublicPairs(t *testing.T) {
	d := delivered(t)
	verified, err := d.verify(t, d.bytes(t))
	if err != nil {
		t.Fatal(err)
	}
	received := d.exposure()["pairs"].([]any)
	if len(received) != 3 || len(verified.Pairs) != len(received) {
		t.Fatal("pairs", len(verified.Pairs), "of", len(received))
	}
	for i, item := range received {
		pair := item.(map[string]any)
		if _, named := pair["baselineGroupId"]; !named || len(pair) != 16 {
			t.Fatal("the vector has another pair", pair)
		}
		delete(pair, "baselineGroupId")
		want, err := canonicaljson.Marshal(pair)
		if err != nil || verified.Pairs[i] != string(want) {
			t.Fatalf("pair %d = %s\nwant %s %v", i, verified.Pairs[i], want, err)
		}
	}
}

func TestVerifyRefusesUnorderedPairs(t *testing.T) {
	for name, c := range map[string]struct {
		change func(pairs []any)
		want   string
	}{
		"another order": {func(pairs []any) { pairs[0], pairs[1] = pairs[1], pairs[0] }, CodePayloadParse},
		"repeated pair": {func(pairs []any) { pairs[1] = pairs[0] }, CodePayloadParse},
	} {
		d := delivered(t)
		c.change(d.exposure()["pairs"].([]any))
		d.reseal(t)
		if _, err := d.verify(t, d.bytes(t)); RejectionCode(err) != c.want {
			t.Errorf("%s = %v", name, err)
		}
	}
}
