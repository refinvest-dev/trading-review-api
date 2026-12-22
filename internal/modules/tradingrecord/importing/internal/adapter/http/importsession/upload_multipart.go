package importsession

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/strictjson"
)

const maxUploadMetadata = 8 << 10
const maxUploadPartHeaders = 8 << 10
const maxUploadFileBytes int64 = 52_428_800
const maxUploadEnvelope = maxUploadFileBytes + (64 << 10)

// The admission slot bounds this buffer's lifetime and concurrency. The local
// RIA1 storage adapter has its own working buffers and receives ordinary io.Reader.
func readUploadMultipart(ctx context.Context, w http.ResponseWriter, r *http.Request) (importartifact.UploadInput, []byte, error) {
	rawType, ok := ownertransport.SingleHeader(r.Header, "Content-Type", 256)
	if !ok || r.Body == nil || len(r.Trailer) != 0 || len(r.Header.Values("Content-Encoding")) != 0 ||
		len(r.Header.Values("Trailer")) != 0 {
		return importartifact.UploadInput{}, nil, importartifact.ErrInvalidArgument
	}
	media, params, err := mime.ParseMediaType(rawType)
	if err != nil {
		return importartifact.UploadInput{}, nil, importartifact.ErrInvalidArgument
	}
	if media != "multipart/form-data" {
		return importartifact.UploadInput{}, nil, importartifact.ErrUnsupportedMedia
	}
	boundary := params["boundary"]
	if len(params) != 1 || !validUploadBoundary(boundary) {
		return importartifact.UploadInput{}, nil, importartifact.ErrInvalidArgument
	}
	if r.ContentLength > maxUploadEnvelope {
		return importartifact.UploadInput{}, nil, importartifact.ErrTooLarge
	}
	if err := ctx.Err(); err != nil {
		return importartifact.UploadInput{}, nil, err
	}

	deadline, bounded := ctx.Deadline()
	controller := http.NewResponseController(w)
	if !bounded || controller.SetReadDeadline(deadline) != nil {
		return importartifact.UploadInput{}, nil, importartifact.ErrUnavailable
	}
	// Release the read deadline after a completed body; a timed-out connection
	// remains unusable and the error response closes HTTP/1 admission.
	body := http.MaxBytesReader(w, r.Body, maxUploadEnvelope)
	reader := multipart.NewReader(body, boundary)
	var input importartifact.UploadInput
	var file []byte
	var fileType string
	seenMetadata := false
	complete := false
	defer func() {
		if !complete {
			clear(file)
		} else {
			_ = controller.SetReadDeadline(time.Time{})
		}
	}()
	for range 2 {
		part, err := reader.NextRawPart()
		if err != nil {
			return importartifact.UploadInput{}, nil, uploadFramingError(ctx, err)
		}
		t, err := uploadPartType(part)
		if err != nil {
			return importartifact.UploadInput{}, nil, err
		}
		switch part.FormName() {
		case "metadata":
			if seenMetadata {
				return importartifact.UploadInput{}, nil, importartifact.ErrInvalidArgument
			}
			input, err = readUploadMetadata(part, t)
			seenMetadata = true
		case "file":
			if file != nil {
				return importartifact.UploadInput{}, nil, importartifact.ErrInvalidArgument
			}
			fileType = t
			if !uploadFileType(t) {
				return importartifact.UploadInput{}, nil, importartifact.ErrUnsupportedMedia
			}
			file, err = io.ReadAll(io.LimitReader(part, maxUploadFileBytes+1))
			if int64(len(file)) > maxUploadFileBytes {
				return importartifact.UploadInput{}, nil, importartifact.ErrTooLarge
			}
		default:
			return importartifact.UploadInput{}, nil, importartifact.ErrInvalidArgument
		}
		if err != nil {
			return importartifact.UploadInput{}, nil, uploadFramingError(ctx, err)
		}
	}

	// Only the exact EOF from NextRawPart means a final boundary. A wrapped EOF
	// is a malformed stream. Consume any epilogue under the same envelope cap.
	if _, err := reader.NextRawPart(); err != io.EOF {
		return importartifact.UploadInput{}, nil, uploadFramingError(ctx, err)
	}
	if _, err := io.Copy(io.Discard, body); err != nil {
		return importartifact.UploadInput{}, nil, uploadFramingError(ctx, err)
	}
	if !seenMetadata || file == nil || len(r.Trailer) != 0 {
		return importartifact.UploadInput{}, nil, importartifact.ErrInvalidArgument
	}
	if input.ContentType != fileType {
		return importartifact.UploadInput{}, nil, importartifact.ErrUnsupportedMedia
	}
	if int64(len(file)) != input.ByteSize {
		return importartifact.UploadInput{}, nil, importartifact.ErrChecksum
	}
	if err := ctx.Err(); err != nil {
		return importartifact.UploadInput{}, nil, err
	}

	complete = true
	return input, file, nil
}

func validUploadBoundary(value string) bool {
	if len(value) == 0 || len(value) > 70 || value[len(value)-1] == ' ' {
		return false
	}
	for i := range len(value) {
		c := value[i]
		if !(c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' ||
			strings.IndexByte("'()+_,-./:=? ", c) >= 0) {
			return false
		}
	}
	return true
}

func uploadPartType(part *multipart.Part) (string, error) {
	size := 0
	for name, values := range part.Header {
		for _, value := range values {
			size += len(name) + len(value) + 4
		}
	}
	_, disposition := ownertransport.SingleHeader(http.Header(part.Header), "Content-Disposition", maxUploadPartHeaders)
	if size > maxUploadPartHeaders || !disposition || len(part.Header.Values("Content-Transfer-Encoding")) != 0 ||
		len(part.Header.Values("Content-Encoding")) != 0 {
		return "", importartifact.ErrInvalidArgument
	}
	rawType, ok := ownertransport.SingleHeader(http.Header(part.Header), "Content-Type", 128)
	media, _, err := mime.ParseMediaType(rawType)
	if !ok || err != nil {
		return "", importartifact.ErrUnsupportedMedia
	}
	return media, nil
}

func readUploadMetadata(part io.Reader, contentType string) (importartifact.UploadInput, error) {
	if contentType != "application/json" {
		return importartifact.UploadInput{}, importartifact.ErrInvalidArgument
	}

	raw, err := io.ReadAll(io.LimitReader(part, maxUploadMetadata+1))
	if err != nil {
		return importartifact.UploadInput{}, err
	}
	defer clear(raw)
	if len(raw) > maxUploadMetadata {
		return importartifact.UploadInput{}, importartifact.ErrInvalidArgument
	}
	fields, err := strictjson.Object(raw, "role", "filename", "contentType", "byteSize", "sha256", "dialectCandidate")
	if err != nil || len(fields) != 6 {
		return importartifact.UploadInput{}, importartifact.ErrInvalidArgument
	}
	var input importartifact.UploadInput
	var filename *string
	if json.Unmarshal(fields["filename"], &filename) != nil || filename == nil || !validUploadFilename(*filename) ||
		json.Unmarshal(fields["role"], &input.Role) != nil || json.Unmarshal(fields["contentType"], &input.ContentType) != nil ||
		json.Unmarshal(fields["sha256"], &input.SHA256) != nil || json.Unmarshal(fields["dialectCandidate"], &input.DialectCandidate) != nil {
		return importartifact.UploadInput{}, importartifact.ErrInvalidArgument
	}
	input.ByteSize, err = strconv.ParseInt(string(fields["byteSize"]), 10, 64)
	if err != nil || input.ByteSize <= 0 {
		return importartifact.UploadInput{}, importartifact.ErrInvalidArgument
	}
	if input.ByteSize > maxUploadFileBytes {
		return importartifact.UploadInput{}, importartifact.ErrTooLarge
	}
	if !uploadFileType(input.ContentType) {
		return importartifact.UploadInput{}, importartifact.ErrUnsupportedMedia
	}
	return input, nil
}

func validUploadFilename(value string) bool {
	name := value[strings.LastIndexAny(value, "/\\")+1:]
	if strings.TrimSpace(name) == "" {
		return false
	}
	units := 0
	for _, r := range name {
		units += utf16.RuneLen(r)
		if units > 255 || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func uploadFileType(value string) bool {
	return value == "text/csv" || value == "application/vnd.ms-excel"
}

func uploadFramingError(ctx context.Context, err error) error {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.Is(err, os.ErrDeadlineExceeded):
		return importartifact.ErrBodyDeadline
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, importartifact.ErrTooLarge), errors.As(err, &tooLarge):
		return importartifact.ErrTooLarge
	case errors.Is(err, importartifact.ErrUnsupportedMedia):
		return importartifact.ErrUnsupportedMedia
	default:
		return importartifact.ErrInvalidArgument
	}
}
