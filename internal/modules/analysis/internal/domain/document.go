package domain

import (
	"encoding/json"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
	"github.com/refinvest-dev/trading-review-api/internal/platform/strictjson"
)

// document reads the exact objects of one received document and keeps the first failure.
type document struct {
	failure, err error
}

func (d *document) fail() { d.err = d.failure }

// object accepts exactly the named properties.
func (d *document) object(raw []byte, names ...string) map[string]json.RawMessage {
	values, err := strictjson.Object(raw, names...)
	if err != nil || len(values) != len(names) {
		d.fail()
		return nil
	}
	return values
}

// objectWithOptional accepts the named properties and, at most, the optional one.
func (d *document) objectWithOptional(raw []byte, optional string, names ...string) map[string]json.RawMessage {
	values, err := strictjson.Object(raw, append([]string{optional}, names...)...)
	if err != nil {
		d.fail()
		return nil
	}
	for _, name := range names {
		if _, ok := values[name]; !ok {
			d.fail()
		}
	}
	return values
}

func (d *document) text(raw json.RawMessage) string {
	var value string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &value) != nil {
		d.fail()
	}
	return value
}

func (d *document) integer(raw json.RawMessage) int64 {
	if !canonicaljson.IsInteger(string(raw)) {
		d.fail()
		return 0
	}
	value, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil {
		d.fail()
	}
	return value
}

func (d *document) fixed(raw json.RawMessage, want string) {
	if d.text(raw) != want {
		d.fail()
	}
}

func (d *document) fixedNumber(raw json.RawMessage, want string) {
	if string(raw) != want {
		d.fail()
	}
}
