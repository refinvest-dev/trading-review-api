// Package rawartifact owns the descriptor values of an uploaded raw artifact that Import,
// normalization, deletion and raw storage share.
package rawartifact

import (
	"encoding/hex"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxBytes int64 = 52_428_800

const (
	TradeHistoryRole    = "TRADE_HISTORY"
	PositionHistoryRole = "POSITION_HISTORY"
)

type Content struct {
	Role, ContentType        string
	ByteSize                 int64
	SHA256, DialectCandidate string
}

func (c Content) Valid() bool {
	dialect, ok := artifactDialect(c.Role)
	return ok && (c.DialectCandidate == "AUTO" || c.DialectCandidate == dialect) &&
		(c.ContentType == "text/csv" || c.ContentType == "application/vnd.ms-excel") &&
		c.ByteSize >= 1 && c.ByteSize <= MaxBytes && hexSHA256(c.SHA256)
}

func artifactDialect(role string) (string, bool) {
	switch role {
	case TradeHistoryRole:
		return "BINANCE_USDS_TRADE_HISTORY_V1", true
	case PositionHistoryRole:
		return "BINANCE_USDS_POSITION_HISTORY_V1", true
	default:
		return "", false
	}
}

func hexSHA256(value string) bool {
	var digest [32]byte
	if len(value) != hex.EncodedLen(len(digest)) {
		return false
	}
	_, err := hex.Decode(digest[:], []byte(value))
	return err == nil && hex.EncodeToString(digest[:]) == value
}

// Object is the private encrypted descriptor kept with an uploaded artifact.
type Object struct {
	Key, KeyVersion string
	WrappedDEK      []byte
}

func (o Object) Valid() bool {
	return validDescriptorField(o.Key, 160) && validDescriptorField(o.KeyVersion, 80) && len(o.WrappedDEK) > 0
}

func validDescriptorField(value string, maxRunes int) bool {
	return utf8.ValidString(value) && strings.TrimSpace(value) != "" && utf8.RuneCountInString(value) <= maxRunes &&
		strings.IndexFunc(value, unicode.IsControl) == -1
}
