package importpins

import (
	"context"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

type supplySchemas map[string]*jsonschema.Schema

type denySupplySchemaLoader struct{}

func (denySupplySchemaLoader) Load(string) (any, error) { return nil, ErrSupplySchema }

func compileSupplySchemas() (supplySchemas, error) {
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.UseLoader(denySupplySchemaLoader{})
	const base = "https://trading-review.invalid/schema/"
	for name, raw := range supplySchemaDocuments {
		document, err := jsonschema.UnmarshalJSON(strings.NewReader(raw))
		if err != nil || compiler.AddResource(base+name, document) != nil {
			return nil, ErrSupplySchema
		}
	}
	result := supplySchemas{}
	for _, kind := range []string{"manifest", "evidence", "terms", "release", "approval"} {
		schema, err := compiler.Compile(base + "import-pin-" + kind + "-v1.schema.json")
		if err != nil {
			return nil, ErrSupplySchema
		}
		result[kind] = schema
	}
	return result, nil
}

func (s supplySchemas) decode(ctx context.Context, kind, raw string, target any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	depth := map[string]int{"manifest": 4, "evidence": 2, "terms": 3, "release": 4, "approval": 4}[kind]
	limit := map[string]int{"manifest": pinport.MaxManifestBytes, "evidence": pinport.MaxEvidenceBytes,
		"terms": pinport.MaxTermsBytes, "release": maxReleaseBytes, "approval": maxApprovalBytes}[kind]
	schema := s[kind]
	if len(raw) > limit {
		return pinport.ErrBudget
	}
	if schema == nil || !utf8.ValidString(raw) || strings.HasPrefix(raw, "\ufeff") || !validEscapes(raw) {
		return ErrSupplySchema
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := scanSupplyJSON(decoder, 1, depth, ""); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return ErrSupplySchema
	}
	document, err := jsonschema.UnmarshalJSON(strings.NewReader(raw))
	if err != nil {
		return ErrSupplySchema
	}
	if err := supplyCollectionBudget(kind, document); err != nil {
		return err
	}
	if schema.Validate(document) != nil {
		return ErrSupplySchema
	}
	if err := json.Unmarshal([]byte(raw), target); err != nil {
		return ErrSupplySchema
	}
	return ctx.Err()
}

func supplyCollectionBudget(kind string, document any) error {
	object, ok := document.(map[string]any)
	if !ok {
		return ErrSupplySchema
	}
	field, limit := "profiles", 16
	if kind == "approval" {
		field = "approvedBindings"
	}
	if kind == "terms" {
		field, limit = "instruments", 128
	}
	if items, ok := object[field].([]any); ok && len(items) > limit {
		return pinport.ErrBudget
	}
	if kind == "manifest" {
		if bindings, ok := object["policyBindings"].(map[string]any); ok && len(bindings) > 16 {
			return pinport.ErrBudget
		}
	}
	return nil
}

func scanSupplyJSON(d *json.Decoder, depth, limit int, key string) error {
	token, err := d.Token()
	if err != nil {
		return ErrSupplySchema
	}
	if number, ok := token.(json.Number); ok {
		switch key {
		case "schemaVersion":
			if number.String() != "1" {
				return ErrSupplySchema
			}
		case "settlementPrecision":
			n, err := strconv.ParseInt(number.String(), 10, 64)
			if err != nil || n < 0 || n > 100 {
				return ErrSupplySchema
			}
		default:
			// V1 has no other numeric fields. Reject before any arbitrary-exponent arithmetic.
			return ErrSupplySchema
		}
	}
	delimiter, container := token.(json.Delim)
	if !container {
		return nil
	}
	if depth > limit {
		return pinport.ErrBudget
	}
	switch delimiter {
	case '{':
		seen := map[string]bool{}
		for d.More() {
			field, err := d.Token()
			name, ok := field.(string)
			if err != nil || !ok || seen[name] {
				return ErrSupplySchema
			}
			seen[name] = true
			if err := scanSupplyJSON(d, depth+1, limit, name); err != nil {
				return err
			}
		}
		end, err := d.Token()
		if err != nil || end != json.Delim('}') {
			return ErrSupplySchema
		}
	case '[':
		for d.More() {
			if err := scanSupplyJSON(d, depth+1, limit, ""); err != nil {
				return err
			}
		}
		end, err := d.Token()
		if err != nil || end != json.Delim(']') {
			return ErrSupplySchema
		}
	default:
		return ErrSupplySchema
	}
	return nil
}
