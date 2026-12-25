package domain

import (
	"encoding/json"
	"math/big"
	"regexp"
	"slices"
	"time"

	analysis "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

var (
	canonicalDecimal = regexp.MustCompile(`^(0|-?[1-9][0-9]*|-?(0|[1-9][0-9]*)\.[0-9]*[1-9])$`)
	numeratorText    = regexp.MustCompile(`^(0|-?[1-9][0-9]*)$`)
	denominatorText  = regexp.MustCompile(`^[1-9][0-9]*$`)
)

// shape reads the values of one item and keeps the first thing wrong with it. Reading goes on with zero values
// after that, so a caller asks once at the end.
type shape struct{ code string }

func (s *shape) fail(code string) {
	if s.code == "" {
		s.code = code
	}
}

// require refuses what the schema does not allow.
func (s *shape) require(ok bool) {
	if !ok {
		s.fail(CodeSchema)
	}
}

// canonical refuses a value that has another canonical spelling or order.
func (s *shape) canonical(ok bool) {
	if !ok {
		s.fail(CodePayloadParse)
	}
}

// object takes a value with exactly the named properties.
func (s *shape) object(value any, names ...string) map[string]any {
	object, ok := value.(map[string]any)
	if !ok || len(object) != len(names) {
		s.fail(CodeSchema)
		return nil
	}
	for _, name := range names {
		if _, present := object[name]; !present {
			s.fail(CodeSchema)
			return nil
		}
	}

	return object
}

func (s *shape) array(value any) []any {
	items, ok := value.([]any)
	s.require(ok)

	return items
}

func (s *shape) text(value any) string {
	text, ok := value.(string)
	s.require(ok && text != "")

	return text
}

func (s *shape) nullableText(value any) (string, bool) {
	if value == nil {
		return "", false
	}

	return s.text(value), true
}

func (s *shape) oneOf(value any, allowed ...string) string {
	text := s.text(value)
	s.require(slices.Contains(allowed, text))

	return text
}

func (s *shape) boolean(value any) {
	_, ok := value.(bool)
	s.require(ok)
}

func (s *shape) sha256(value any) string {
	text := s.text(value)
	s.require(analysis.IsSHA256(text))

	return text
}

func (s *shape) moment(value any) string {
	text := s.text(value)
	_, err := time.Parse(time.RFC3339Nano, text)
	s.require(err == nil)

	return text
}

// integer takes a non-negative safe integer.
func (s *shape) integer(value any) int64 {
	number, ok := value.(json.Number)
	if !ok {
		s.fail(CodeSchema)
		return 0
	}
	n, err := number.Int64()
	if !canonicaljson.IsInteger(string(number)) || err != nil || n > canonicaljson.MaxSafeInteger {
		s.fail(CodePayloadParse)
		return 0
	}

	return n
}

func (s *shape) decimal(value any) {
	s.canonical(canonicalDecimal.MatchString(s.text(value)))
}

// rational takes a coprime fraction with a positive denominator; zero is 0/1.
func (s *shape) rational(value any) {
	fraction := s.object(value, "numerator", "denominator")
	numerator, denominator := s.text(fraction["numerator"]), s.text(fraction["denominator"])
	if !numeratorText.MatchString(numerator) || !denominatorText.MatchString(denominator) {
		s.fail(CodePayloadParse)
		return
	}

	var n, d big.Int
	n.SetString(numerator, 10)
	d.SetString(denominator, 10)
	s.canonical(n.GCD(nil, nil, n.Abs(&n), &d).IsInt64() && n.Int64() == 1)
}

// rationalWhen takes a rational exactly when present is true and null otherwise.
func (s *shape) rationalWhen(present bool, value any) {
	if s.when(present, value) {
		s.rational(value)
	}
}

// distributionWhen takes a distribution exactly when present is true and null otherwise.
func (s *shape) distributionWhen(present bool, value any) {
	if s.when(present, value) {
		s.distribution(value)
	}
}

func (s *shape) when(present bool, value any) bool {
	s.require(present == (value != nil))

	return present && value != nil
}

func (s *shape) distribution(value any) {
	statistics := []string{"minimum", "p25", "median", "p75", "maximum", "mean"}
	object := s.object(value, append([]string{"count"}, statistics...)...)
	some := s.integer(object["count"]) > 0
	for _, name := range statistics {
		s.rationalWhen(some, object[name])
	}
}

// identifiers takes a sorted set of IDs.
func (s *shape) identifiers(value any) []string {
	items := s.array(value)
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = s.text(item)
		s.canonical(i == 0 || canonicaljson.CompareUTF16(ids[i-1], ids[i]) < 0)
	}

	return ids
}

// ordered requires each key to follow the one before it. Equal keys are allowed unless unique.
type ordered struct {
	shape  *shape
	unique bool
	last   []string
}

func (o *ordered) next(key ...string) {
	if o.last != nil {
		order := 0
		for i := range key {
			if order = canonicaljson.CompareUTF16(o.last[i], key[i]); order != 0 {
				break
			}
		}
		o.shape.canonical(order < 0 || order == 0 && !o.unique)
	}
	o.last = key
}
