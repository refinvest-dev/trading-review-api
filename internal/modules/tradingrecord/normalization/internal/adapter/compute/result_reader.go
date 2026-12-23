package compute

import (
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"strings"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/domain"
)

// Local parser capacity, the same values Core configures by default.
const (
	maxDepth  = 64
	maxString = 1 << 20
	maxName   = 256
	maxTokens = 5_000_000
	// maxItemBytes bounds the text of one collection member or plain property, except a supplement row.
	maxItemBytes = 4 << 20
	// maxSupplementRowBytes bounds one row of the V2 supplement. The row names the records of every allocation
	// of its review unit and grows faster than the unit, so the same bound would refuse under V2 a unit that V1
	// accepts.
	maxSupplementRowBytes = 8 << 20
)

type sectionRead struct {
	section string
	// maximum bounds an array that stays inside its parent document; zero streams the members out.
	maximum int
}

var (
	rootSections = map[string]sectionRead{
		"artifactCoverages":       {section: domain.ArtifactCoverages},
		"canonicalRecords":        {section: domain.CanonicalRecords},
		"sourceEvidenceSnapshots": {section: domain.SourceEvidenceSnapshots},
		"capability":              {section: domain.Capabilities},
	}
	manifestSections = map[string]sectionRead{
		"reviewUnits":           {section: domain.ReviewUnits},
		"reconciliationMatches": {section: domain.ReconciliationMatches},
		"reconciliationIssues":  {section: domain.ReconciliationIssues},
		"artifactCoverages":     {maximum: 2},
		"capability":            {maximum: 64},
	}
)

// Read implements the strict streaming read of a payload. Duplicate names and invalid UTF-8 are refused, and
// no collection is held in memory.
func (c *Client) Read(payload io.Reader, pin normalizationrun.ResultPin, accept func(section string, value any) error) (
	map[string]any, error,
) {
	return ReadResult(payload, pin, accept)
}

func ReadResult(payload io.Reader, pin normalizationrun.ResultPin, accept func(section string, value any) error) (
	map[string]any, error,
) {
	r := resultReader{decoder: jsontext.NewDecoder(payload), pin: pin, accept: accept}
	root, err := r.root()
	if err == nil {
		// Nothing may follow the document.
		if _, end := r.decoder.ReadToken(); !errors.Is(end, io.EOF) {
			err = failed(domain.PayloadParseFailed)
		}
	}
	if err == nil {
		return root, nil
	}
	if r.rejected != nil {
		return nil, r.rejected
	}
	if _, safe := domain.ResultCode(err); safe {
		return nil, err
	}
	return nil, failed(domain.PayloadParseFailed)
}

type resultReader struct {
	decoder *jsontext.Decoder
	pin     normalizationrun.ResultPin
	accept  func(string, any) error
	// rejected keeps the failure of accept, which is returned as it is.
	rejected      error
	tokens, bytes int
	// limit is the bound of the value being built.
	limit int
}

func failed(code string) error { return domain.ResultError{Code: code} }

func (r *resultReader) token() (jsontext.Token, error) {
	token, err := r.decoder.ReadToken()
	if err != nil {
		return token, err
	}
	// Local capacity limits are not a judgment about the data.
	if r.tokens++; r.tokens > maxTokens || r.decoder.StackDepth() > maxDepth {
		return token, failed(domain.TemporaryFailure)
	}
	return token, nil
}

func (r *resultReader) expect(kind jsontext.Kind) error {
	token, err := r.token()
	if err == nil && token.Kind() != kind {
		err = failed(domain.PayloadParseFailed)
	}
	return err
}

// members calls each for every property of the object that starts next.
func (r *resultReader) members(each func(name string) error) error {
	if err := r.expect('{'); err != nil {
		return err
	}
	for r.decoder.PeekKind() != '}' {
		token, err := r.token()
		if err != nil {
			return err
		}
		if token.Kind() != '"' {
			return failed(domain.PayloadParseFailed)
		}
		name := token.String()
		if len(name) > maxName {
			return failed(domain.TemporaryFailure)
		}
		if err := each(name); err != nil {
			return err
		}
	}
	return r.expect('}')
}

// elements calls each for every value of the array that starts next, each within limit.
func (r *resultReader) elements(limit int, each func(value any) error) error {
	if err := r.expect('['); err != nil {
		return err
	}
	for r.decoder.PeekKind() != ']' {
		value, err := r.item(limit)
		if err != nil {
			return err
		}
		if err := each(value); err != nil {
			return err
		}
	}
	return r.expect(']')
}

// item reads one value of at most limit bytes of text.
func (r *resultReader) item(limit int) (any, error) {
	r.bytes, r.limit = 0, limit
	return r.value()
}

func (r *resultReader) value() (any, error) {
	switch r.decoder.PeekKind() {
	case '{':
		object := map[string]any{}
		err := r.members(func(name string) error {
			if err := r.spend(len(name), name); err != nil {
				return err
			}
			value, err := r.value()
			object[name] = value
			return err
		})
		return object, err
	case '[':
		items := []any{}
		if err := r.expect('['); err != nil {
			return nil, err
		}
		for r.decoder.PeekKind() != ']' {
			value, err := r.value()
			if err != nil {
				return nil, err
			}
			items = append(items, value)
		}
		return items, r.expect(']')
	}

	token, err := r.token()
	if err != nil {
		return nil, err
	}
	switch token.Kind() {
	case 'n':
		return nil, r.spend(4, "")
	case 't', 'f':
		return token.Bool(), r.spend(5, "")
	case '"':
		text := token.String()
		return text, r.spend(len(text), text)
	case '0':
		text := token.String()
		return json.Number(text), r.spend(len(text), "")
	}
	return nil, failed(domain.PayloadParseFailed)
}

// spend counts the size of the value being built. PostgreSQL cannot store a NUL character in it.
func (r *resultReader) spend(size int, text string) error {
	if r.bytes += size + 1; r.bytes > r.limit || len(text) > maxString {
		return failed(domain.TemporaryFailure)
	}
	if strings.IndexByte(text, 0) >= 0 {
		return failed(domain.SchemaUnsupported)
	}
	return nil
}

func (r *resultReader) emit(section string, value any) error {
	if err := r.accept(section, value); err != nil {
		r.rejected = err
		return err
	}
	return nil
}

// collection reads one array property and returns what stays in the parent document.
func (r *resultReader) collection(read sectionRead) (any, error) {
	kept := []any{}
	err := r.elements(maxItemBytes, func(value any) error {
		if read.section != "" {
			return r.emit(read.section, value)
		}
		if len(kept) >= read.maximum {
			return failed(domain.CountMismatch)
		}
		kept = append(kept, value)
		return nil
	})
	return kept, err
}

func (r *resultReader) root() (map[string]any, error) {
	root := map[string]any{}
	err := r.members(func(name string) error {
		if name == domain.SupplementRootField {
			value, err := r.supplement()
			root[name] = value
			return err
		}
		if !domain.RootField(name) {
			return failed(domain.SchemaUnsupported)
		}
		var (
			value any
			err   error
		)
		if read, streamed := rootSections[name]; streamed {
			value, err = r.collection(read)
		} else {
			switch name {
			case "reconciliationManifest":
				value, err = r.manifest()
			case "qualityReport":
				value, err = r.quality()
			default:
				value, err = r.item(maxItemBytes)
			}
		}
		root[name] = value
		return err
	})
	root[domain.StageFormatField] = domain.StageFormat
	return root, err
}

func (r *resultReader) manifest() (any, error) {
	manifest := map[string]any{}
	err := r.members(func(name string) error {
		if !domain.ManifestField(name) {
			return failed(domain.SchemaUnsupported)
		}
		var (
			value any
			err   error
		)
		if read, array := manifestSections[name]; array {
			value, err = r.collection(read)
		} else {
			value, err = r.item(maxItemBytes)
		}
		manifest[name] = value
		return err
	})
	if err != nil {
		return nil, err
	}
	return manifest, r.emit(domain.ReconciliationManifest, manifest)
}

// supplement stages the V2 supplement and leaves an empty object in the base document. Under another pair it is
// read past and only its presence is kept: refusing it here would hide that the payload declares the other pair.
func (r *resultReader) supplement() (any, error) {
	if r.pin != normalizationrun.ResultPinV2 {
		return map[string]any{}, r.discard()
	}
	if err := r.require('{'); err != nil {
		return nil, err
	}
	singleton := map[string]any{}
	err := r.members(func(name string) error {
		switch name {
		case "schemaVersion":
			value, err := r.item(maxItemBytes)
			singleton[name] = value
			return err
		case domain.SupplementRowsField:
			singleton[name] = []any{}
			return r.supplementRows()
		}
		return failed(domain.SchemaUnsupported)
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{}, r.emit(normalizationrun.AnalyticsInputSupplement, singleton)
}

// supplementRows stages one row per review unit and judges their order, which storage does not keep.
func (r *resultReader) supplementRows() error {
	if err := r.require('['); err != nil {
		return err
	}
	previous := ""
	return r.elements(maxSupplementRowBytes, func(value any) error {
		next, err := domain.NextSupplementRow(previous, value)
		if err != nil {
			return err
		}
		previous = next
		return r.emit(domain.AnalyticsInputSupplementRows, value)
	})
}

// require refuses a supplement value of another type. A broken document is left to the next read to report.
func (r *resultReader) require(kind jsontext.Kind) error {
	if next := r.decoder.PeekKind(); next != kind && next != 0 {
		return failed(domain.SchemaUnsupported)
	}
	return nil
}

// discard reads one value without keeping it, under the same token and depth limits.
func (r *resultReader) discard() error {
	depth := r.decoder.StackDepth()
	for {
		if _, err := r.token(); err != nil {
			return err
		}
		if r.decoder.StackDepth() == depth {
			return nil
		}
	}
}

// quality stages the report without its issues and leaves an empty object in the base document.
func (r *resultReader) quality() (any, error) {
	quality := map[string]any{}
	err := r.members(func(name string) error {
		var (
			value any
			err   error
		)
		if name == "validationIssues" {
			value, err = r.collection(sectionRead{section: domain.ValidationIssues})
		} else {
			value, err = r.item(maxItemBytes)
		}
		quality[name] = value
		return err
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{}, r.emit(domain.QualityReport, quality)
}
