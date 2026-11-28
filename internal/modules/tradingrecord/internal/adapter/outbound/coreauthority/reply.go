package coreauthority

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
	"github.com/refinvest-dev/trading-review-api/internal/platform/strictjson"
)

func decision(data []byte, expected authority.Expected, checkID string) (authority.Decision, error) {
	if !expected.Profile.Valid() {
		return authority.Decision{}, owneradmission.ErrAuthorityUnavailable
	}
	values, err := strictjson.Object(data, "active", "checkId", "tokenSha256", "checkedAt", "sub", "actor", "iss", "aud", "scope", "jti", "exp", "policyRevision")
	if err != nil {
		return authority.Decision{}, owneradmission.ErrAuthorityUnavailable
	}
	active := string(bytes.TrimSpace(values["active"]))
	if active != "true" && active != "false" {
		return authority.Decision{}, owneradmission.ErrAuthorityUnavailable
	}
	id, idOK := stringValue(values["checkId"])
	hash, hashOK := stringValue(values["tokenSha256"])
	checked, checkedOK := stringValue(values["checkedAt"])
	checkedAt, err := time.Parse(time.RFC3339Nano, checked)
	_, zone := checkedAt.Zone()
	sum := sha256.Sum256([]byte(expected.Token))
	if !idOK || !hashOK || !checkedOK || id != checkID || hash != hex.EncodeToString(sum[:]) || err != nil || zone != 0 {
		return authority.Decision{}, owneradmission.ErrAuthorityUnavailable
	}
	if active == "false" {
		if len(values) != 4 {
			return authority.Decision{}, owneradmission.ErrAuthorityUnavailable
		}
		return authority.Decision{}, owneradmission.ErrMemberDenied
	}
	if len(values) != 12 {
		return authority.Decision{}, owneradmission.ErrAuthorityUnavailable
	}
	for field, want := range map[string]string{
		"sub": expected.Subject, "actor": expected.Actor, "iss": expected.Issuer,
		"aud": expected.Profile.Audience(), "scope": expected.Profile.Scope(), "jti": expected.JTI,
	} {
		actual, ok := stringValue(values[field])
		if !ok || actual != want {
			return authority.Decision{}, owneradmission.ErrAuthorityUnavailable
		}
	}
	exp, err := strconv.ParseInt(string(values["exp"]), 10, 64)
	revision, ok := stringValue(values["policyRevision"])
	if err != nil || exp != expected.ExpiresAt || !ok || !positiveID(revision) {
		return authority.Decision{}, owneradmission.ErrAuthorityUnavailable
	}
	return authority.Decision{MemberID: expected.Subject, PolicyRevision: revision}, nil
}

func stringValue(raw json.RawMessage) (string, bool) {
	var value string
	err := json.Unmarshal(raw, &value)
	return value, err == nil && value != ""
}

func positiveID(value string) bool {
	n, err := strconv.ParseInt(value, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == value
}
