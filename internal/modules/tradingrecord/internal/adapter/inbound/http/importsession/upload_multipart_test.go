package importsession

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
)

func TestUploadMultipartChecksActualFileSizeWithoutContentLength(t *testing.T) {
	for _, size := range []int64{maxUploadFileBytes, maxUploadFileBytes + 1} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			const opening = "--fixture\r\nContent-Disposition: form-data; name=file\r\nContent-Type: text/csv\r\n\r\n"
			const metadata = "\r\n--fixture\r\nContent-Disposition: form-data; name=metadata\r\nContent-Type: application/json\r\n\r\n"
			const closing = "\r\n--fixture--\r\n"
			description := fmt.Sprintf(`{"filename":"report.csv","role":"TRADE_HISTORY","contentType":"text/csv","byteSize":%d,"sha256":"%s","dialectCandidate":"AUTO"}`,
				maxUploadFileBytes, strings.Repeat("a", 64))
			body := io.MultiReader(strings.NewReader(opening), io.LimitReader(uploadZeroes{}, size),
				strings.NewReader(metadata+description+closing))
			r := httptest.NewRequest(http.MethodPost, "/", body)
			if r.ContentLength != -1 {
				t.Fatal("test request must not advertise a length")
			}
			r.Header.Set("Content-Type", "multipart/form-data; boundary=fixture")
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()

			input, file, err := readUploadMultipart(ctx, uploadRecorder{httptest.NewRecorder()}, r)
			defer clear(file)
			if size > maxUploadFileBytes {
				if !errors.Is(err, importartifact.ErrTooLarge) || file != nil {
					t.Fatalf("oversize input returned %d bytes, %v", len(file), err)
				}
				return
			}
			if err != nil || int64(len(file)) != maxUploadFileBytes || input.ByteSize != maxUploadFileBytes {
				t.Fatalf("exact-limit input returned %d bytes, %v", len(file), err)
			}
		})
	}
}

type uploadZeroes struct{}

func (uploadZeroes) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

type uploadRecorder struct{ *httptest.ResponseRecorder }

func (uploadRecorder) SetReadDeadline(time.Time) error { return nil }
