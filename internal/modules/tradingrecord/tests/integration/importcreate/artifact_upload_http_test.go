package importcreate_test

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
)

func TestImportArtifactUploadHTTPUsesAuthorityAndReplaysAcrossPartOrders(t *testing.T) {
	h := admissionSetup(t)
	options, cmd := uploadFixture(t, h)
	identity := newImportHTTPIdentity(t)
	identity.options.Callers[0].UploadArtifactAllowed = true
	server := serveArtifactUpload(t, h, identity, options, nil)
	token := identity.sign(importAudience, importUploadScope)

	metadata := uploadMetadata(cmd)
	first, media := uploadMultipart(t, metadata, fixtureCSV, "metadata", "file")
	created := sendUpload(t, server, cmd, token, first, media, 201, "")
	second, media := uploadMultipart(t, metadata, fixtureCSV, "file", "metadata")
	replayed := sendUpload(t, server, cmd, token, second, media, 200, "")
	if !reflect.DeepEqual(created, replayed) || created["id"] == nil ||
		created["importSessionId"] != cmd.SessionID || created["uploadStatus"] != "UPLOADED" ||
		created["filename"] != nil || created["sha256"] != cmd.SHA256 || len(created) != 17 {
		t.Fatalf("wrong public Artifact projection: %+v", created)
	}
	if _, leaked := created["objectKey"]; leaked {
		t.Fatal("private storage locator was returned")
	}

	body, media := uploadMultipart(t, metadata, fixtureCSV, "file", "metadata")
	for _, scope := range []string{importScope, importGetScope, importListScope} {
		sendUpload(t, server, cmd, identity.sign(importAudience, scope), body, media, 401, "USER_DELEGATION_INVALID")
	}
	identity.options.Callers[0].UploadArtifactAllowed = false
	withoutGrant := serveArtifactUpload(t, h, identity, options, nil)
	sendUpload(t, withoutGrant, cmd, token, body, media, 403, "CALLER_NOT_ALLOWED")
	if identity.calls.Load() != 2 {
		t.Fatal("wrong scope reached authority or the operation repeated its check")
	}
	assertNoRawCandidate(t, h)
	assertObjectCount(t, options.Root, 1)
}

func TestImportArtifactUploadHTTPRejectsIncompleteMultipartBeforeRegistration(t *testing.T) {
	h := admissionSetup(t)
	options, cmd := uploadFixture(t, h)
	identity := newImportHTTPIdentity(t)
	identity.options.Callers[0].UploadArtifactAllowed = true
	server := serveArtifactUpload(t, h, identity, options, nil)
	token := identity.sign(importAudience, importUploadScope)

	input := uploadMetadata(cmd)
	input["filename"] = nil
	body, media := uploadMultipart(t, input, fixtureCSV, "metadata", "file")
	sendUpload(t, server, cmd, token, body, media, 400, "REQUEST_INVALID")

	input = uploadMetadata(cmd)
	body, media = uploadMultipart(t, input, fixtureCSV, "file", "metadata", "metadata")
	sendUpload(t, server, cmd, token, body, media, 400, "REQUEST_INVALID")
	body, media = uploadMultipart(t, input, fixtureCSV, "metadata", "file")
	sendUpload(t, server, cmd, token, body[:len(body)-20], media, 400, "REQUEST_INVALID")

	input["byteSize"] = cmd.ByteSize + 1
	body, media = uploadMultipart(t, input, fixtureCSV, "file", "metadata")
	sendUpload(t, server, cmd, token, body, media, 422, "CHECKSUM_MISMATCH")
	input["byteSize"] = 52_428_801
	body, media = uploadMultipart(t, input, fixtureCSV, "metadata", "file")
	sendUpload(t, server, cmd, token, body, media, 413, "FILE_TOO_LARGE")
	input = uploadMetadata(cmd)
	input["sha256"] = strings.Repeat("a", 64)
	body, media = uploadMultipart(t, input, fixtureCSV, "metadata", "file")
	sendUpload(t, server, cmd, token, body, media, 422, "CHECKSUM_MISMATCH")

	assertNoRawCandidate(t, h)
	assertObjectCount(t, options.Root, 0)
	var artifacts int
	err := h.pool.QueryRow(h.ctx, `SELECT count(*) FROM trading_source_artifacts`).Scan(&artifacts)
	if err != nil || artifacts != 0 {
		t.Fatalf("incomplete or invalid request registered an Artifact: %d, %v", artifacts, err)
	}
}

func TestImportArtifactUploadHTTPChecksOwnerAndGenerationBeforeFileFirst(t *testing.T) {
	h := admissionSetup(t)
	options, cmd := uploadFixture(t, h)
	identity := newImportHTTPIdentity(t)
	identity.options.Callers[0].UploadArtifactAllowed = true
	var mutate atomic.Bool
	var bodyRead atomic.Bool
	server := serveArtifactUpload(t, h, identity, options, func(r *http.Request) {
		r.Body = &observedUploadBody{ReadCloser: r.Body, before: func() {
			bodyRead.Store(true)
			if mutate.Load() {
				_, err := h.other.Exec(r.Context(), `UPDATE trading_import_sessions
SET deletion_generation=deletion_generation+1 WHERE id=$1::text::bigint`, cmd.SessionID)
				if err != nil {
					t.Errorf("advance generation during stream: %v", err)
				}
			}
		}}
	})
	body, media := uploadMultipart(t, uploadMetadata(cmd), fixtureCSV, "file", "metadata")
	token := identity.sign(importAudience, importUploadScope)
	identity.denied.Store(true)
	sendUpload(t, server, cmd, token, body, media, 403, "MEMBER_ACCESS_DENIED")
	identity.denied.Store(false)
	foreign := identity.signFor(importAudience, importUploadScope, "9007199254740994")
	sendUpload(t, server, cmd, foreign, body, media, 404, "RESOURCE_NOT_FOUND")
	if bodyRead.Load() {
		t.Fatal("file-first body was read despite missing authority or ownership")
	}

	mutate.Store(true)
	sendUpload(t, server, cmd, token, body, media, 410, "RESOURCE_DELETED")
	if !bodyRead.Load() {
		t.Fatal("request did not reach the file-first stream")
	}
	assertNoRawCandidate(t, h)
	assertObjectCount(t, options.Root, 0)
}

func TestImportArtifactUploadHTTPBoundsStalledBody(t *testing.T) {
	h := admissionSetup(t)
	options, cmd := uploadFixture(t, h)
	identity := newImportHTTPIdentity(t)
	identity.options.Callers[0].UploadArtifactAllowed = true
	identity.options.RequestTimeout = 800 * time.Millisecond
	identity.options.AuthorityTimeout = 400 * time.Millisecond
	server := serveArtifactUpload(t, h, identity, options, nil)
	token := identity.sign(importAudience, importUploadScope)
	reader, writer, sent := stalledUploadBody()
	defer reader.Close()
	defer writer.Close()
	request := sessionRequest(t, server.URL, cmd.SessionID+"/artifacts", http.MethodPost, token, reader)
	request.Header.Set("Content-Type", "multipart/form-data; boundary=fixture")
	request.Header.Set("Idempotency-Key", cmd.Key)
	client := *server.Client()
	client.Timeout = 4 * time.Second
	sessionResponseAt(t, &client, request, 504, "REQUEST_DEADLINE_EXCEEDED")
	_ = writer.Close()
	<-sent
	assertNoRawCandidate(t, h)
	assertObjectCount(t, options.Root, 0)
}

func TestImportArtifactUploadHTTPDisconnectLeavesNoCandidate(t *testing.T) {
	h := admissionSetup(t)
	options, cmd := uploadFixture(t, h)
	identity := newImportHTTPIdentity(t)
	identity.options.Callers[0].UploadArtifactAllowed = true
	reading := make(chan struct{})
	server := serveArtifactUpload(t, h, identity, options, func(r *http.Request) {
		r.Body = &observedUploadBody{ReadCloser: r.Body, before: func() { close(reading) }}
	})
	transport := server.Client().Transport.(*http.Transport)
	conn, err := tls.Dial("tcp", server.Listener.Addr().String(), transport.TLSClientConfig.Clone())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatal(err)
	}
	const partial = "--fixture\r\nContent-Disposition: form-data; name=file\r\nContent-Type: text/csv\r\n\r\npartial"
	_, err = fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\nX-RefInvest-User-Delegation: %s\r\n"+
		"Traceparent: %s\r\nIdempotency-Key: %s\r\nContent-Type: multipart/form-data; boundary=fixture\r\n"+
		"Transfer-Encoding: chunked\r\n\r\n%x\r\n%s\r\n",
		sessionGetPath+cmd.SessionID+"/artifacts", server.Listener.Addr(), strings.Repeat("A", 43),
		identity.sign(importAudience, importUploadScope), importTrace, cmd.Key, len(partial), partial)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-reading:
	case <-time.After(4 * time.Second):
		t.Fatal("request did not start reading the body")
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	server.Close()
	assertNoRawCandidate(t, h)
	assertObjectCount(t, options.Root, 0)
}

func stalledUploadBody() (*io.PipeReader, *io.PipeWriter, <-chan struct{}) {
	reader, writer := io.Pipe()
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		_, _ = io.WriteString(writer, "--fixture\r\nContent-Disposition: form-data; name=file\r\nContent-Type: text/csv\r\n\r\npartial")
	}()
	return reader, writer, sent
}

type observedUploadBody struct {
	io.ReadCloser
	before func()
}

func (b *observedUploadBody) Read(p []byte) (int, error) {
	if b.before != nil {
		b.before()
		b.before = nil
	}
	return b.ReadCloser.Read(p)
}

func serveArtifactUpload(t *testing.T, h *harness, identity *importHTTPIdentity,
	options importing.LocalUploadOptions, observe func(*http.Request),
) *httptest.Server {
	t.Helper()
	module, err := tradingrecord.New(h.pool)
	if err != nil {
		t.Fatal(err)
	}
	handler, close, err := module.NewImportArtifactUploadHTTP(h.runner, identity.options, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := close(); err != nil {
			t.Error(err)
		}
	})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if observe != nil {
			observe(r)
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return server
}

func uploadMetadata(cmd importartifact.UploadCommand) map[string]any {
	return map[string]any{"filename": "source.csv", "role": cmd.Role, "contentType": cmd.ContentType,
		"byteSize": cmd.ByteSize, "sha256": cmd.SHA256, "dialectCandidate": cmd.DialectCandidate}
}

func uploadMultipart(t *testing.T, input map[string]any, file []byte, order ...string) ([]byte, string) {
	t.Helper()
	metadata, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, name := range order {
		data, media := metadata, "application/json"
		if name == "file" {
			data, media = file, "text/csv"
		}
		headers := textproto.MIMEHeader{}
		headers.Set("Content-Disposition", "form-data; name="+name)
		headers.Set("Content-Type", media)
		part, err := writer.CreatePart(headers)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return body.Bytes(), writer.FormDataContentType()
}

func sendUpload(t *testing.T, server *httptest.Server, cmd importartifact.UploadCommand, token string,
	body []byte, media string, status int, code string,
) map[string]any {
	t.Helper()
	r := sessionRequest(t, server.URL, cmd.SessionID+"/artifacts", http.MethodPost, token, bytes.NewReader(body))
	r.Header.Set("Content-Type", media)
	r.Header.Set("Idempotency-Key", cmd.Key)
	if status != 201 {
		return sessionResponseAt(t, server.Client(), r, status, code)
	}
	response, err := server.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var result map[string]any
	if response.StatusCode != 201 || response.Header.Get("Cache-Control") != "no-store" ||
		json.NewDecoder(response.Body).Decode(&result) != nil {
		t.Fatalf("expected uncached Artifact 201, got %d", response.StatusCode)
	}
	return result
}
