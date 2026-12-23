package normalizationrun

import (
	"encoding/json"
	"reflect"
)

// VersionSet is the part of a Run's identity a job status must echo.
type VersionSet struct {
	HashSpecification, Hash string
	target                  any
}

// ReadVersionSet reads it from the stored identity of a verified Run.
func ReadVersionSet(identityJSON string) (VersionSet, error) {
	var identity struct {
		HashSpecification string         `json:"hashSpecificationVersion"`
		Target            map[string]any `json:"targetVersionSet"`
	}
	if json.Unmarshal([]byte(identityJSON), &identity) != nil {
		return VersionSet{}, ErrInvalidValue
	}
	hash, _ := identity.Target["versionSetHash"].(string)
	if identity.HashSpecification == "" || !lowerSHA(hash) {
		return VersionSet{}, ErrInvalidValue
	}
	return VersionSet{HashSpecification: identity.HashSpecification, Hash: hash, target: identity.Target}, nil
}

// Matches compares JSON values, so key order and spacing do not matter.
func (v VersionSet) Matches(hashSpecification string, target json.RawMessage) bool {
	var reported any
	return hashSpecification == v.HashSpecification && json.Unmarshal(target, &reported) == nil &&
		reflect.DeepEqual(reported, v.target)
}
