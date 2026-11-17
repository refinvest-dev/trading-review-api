package config

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func envFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestDotEnvSyntaxAndLiteralValues(t *testing.T) {
	input := "\uFEFF# comment\r\nexport A = unquoted # comment\r\nB='literal $A # \\n'\r\nC=\"double\\nline\\t\\\"quote\\\"\\\\$A\" # tail\r\nD=\r\nE=''\r\nF=postgres://user:secret@host/db#fragment\r\nG=$(command)\r\n_8=value=with=equals\r\n"
	want := map[string]string{
		"A":  "unquoted",
		"B":  `literal $A # \n`,
		"C":  "double\nline\t\"quote\"\\$A",
		"D":  "",
		"E":  "",
		"F":  "postgres://user:secret@host/db#fragment",
		"G":  "$(command)",
		"_8": "value=with=equals",
	}
	got, err := parseDotEnv([]byte(input))
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("documented dotenv syntax or literal values changed")
	}
}

func TestDotEnvRejectsInvalidInputWithoutExposingIt(t *testing.T) {
	for name, content := range map[string]string{
		"no assignment":   "private-secret-marker",
		"empty key":       "=private-secret-marker",
		"numeric key":     "1KEY=private-secret-marker",
		"invalid key":     "private-secret-marker=value",
		"duplicate":       "KEY=first\nKEY=private-secret-marker",
		"unclosed single": "KEY='private-secret-marker",
		"unclosed double": "KEY=\"private-secret-marker",
		"quoted tail":     "KEY='private-secret-marker' extra",
		"bad escape":      `KEY="private-secret-marker\q"`,
		"multiline":       "KEY='private-secret-marker\nnext'",
		"nul":             "KEY=private-secret-marker\x00",
		"invalid utf8":    "KEY=private-secret-marker\xff",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := parseDotEnv([]byte(content))
			if err == nil || got != nil {
				t.Fatal("malformed file accepted or partial values returned")
			}

			if strings.Contains(fmt.Sprintf("%+v", err), "private-secret-marker") {
				t.Fatal("dotenv error exposed private input")
			}
		})
	}
}

func TestDotEnvPrecedenceAndRoles(t *testing.T) {
	path := envFile(t, "TRADING_REVIEW_DATABASE_URL=file-secret-url\nTRADING_REVIEW_API_ADDR=127.0.0.1:8011\nTRADING_REVIEW_WORKER_ADDR=127.0.0.1:8012\nTRADING_REVIEW_LOG_LEVEL=DEBUG\n")

	for _, role := range []string{API, Worker} {
		t.Run(role, func(t *testing.T) {
			cfg, err := LoadWithDotEnv(role, path, values(map[string]string{"TRADING_REVIEW_DATABASE_URL": "process-secret-url"}))
			want := "127.0.0.1:8011"
			if role == Worker {
				want = "127.0.0.1:8012"
			}

			if err != nil ||
				cfg.DatabaseURL != "process-secret-url" ||
				cfg.Address != want ||
				cfg.MaxConns != 10 ||
				cfg.LogLevel.String() != "DEBUG" {
				t.Fatal("process/file/default precedence or role selection changed")
			}
		})
	}

	_, err := LoadWithDotEnv(API, path, values(map[string]string{"TRADING_REVIEW_DATABASE_URL": ""}))
	if err == nil || !strings.Contains(err.Error(), "missing TRADING_REVIEW_DATABASE_URL") {
		t.Fatal("explicit empty process value fell back to a file secret")
	}

	_, err = LoadWithDotEnv(API, path, values(map[string]string{"TRADING_REVIEW_LOG_LEVEL": ""}))
	if err == nil {
		t.Fatal("explicit empty process setting silently used file/default")
	}
}

func TestDotEnvDoesNotMutateProcessEnvironment(t *testing.T) {
	t.Setenv("TRADING_REVIEW_LOG_LEVEL", "WARN")
	path := envFile(t, "TRADING_REVIEW_LOG_LEVEL=DEBUG\nTRADING_REVIEW_DATABASE_URL=file-secret-url\n")
	before, existed := os.LookupEnv("TRADING_REVIEW_DATABASE_URL")
	if _, err := LoadWithDotEnv(API, path, values(nil)); err != nil {
		t.Fatal(err)
	}

	after, exists := os.LookupEnv("TRADING_REVIEW_DATABASE_URL")
	if before != after || existed != exists || os.Getenv("TRADING_REVIEW_LOG_LEVEL") != "WARN" {
		t.Fatal("dotenv changed the process environment")
	}
}

func TestDotEnvOptionalFileReadErrorsAndSizeLimit(t *testing.T) {
	lookup := values(map[string]string{"TRADING_REVIEW_DATABASE_URL": "process-secret-url"})
	missing := filepath.Join(t.TempDir(), "missing-private-path")
	if _, err := LoadWithDotEnv(API, missing, lookup); err != nil {
		t.Fatal("absent optional file prevented process configuration")
	}

	if _, err := LoadWithDotEnv(API, missing, values(nil)); err == nil {
		t.Fatal("missing required database setting accepted")
	}

	for _, path := range []string{t.TempDir(), envFile(t, strings.Repeat("#", maxDotEnvBytes+1))} {
		_, err := LoadWithDotEnv(API, path, lookup)
		if err == nil ||
			strings.Contains(err.Error(), path) ||
			strings.Contains(err.Error(), "process-secret-url") {
			t.Fatal("read/size failure accepted or exposed private context")
		}
	}

	boundary := envFile(t, strings.Repeat("#", maxDotEnvBytes))
	if _, err := LoadWithDotEnv(API, boundary, lookup); err != nil {
		t.Fatal("file at exact size limit rejected")
	}

	if _, err := LoadWithDotEnv(API, envFile(t, "KEY='broken"), lookup); err == nil {
		t.Fatal("process settings hid a malformed existing file")
	}
}

func TestDotEnvInvalidDependenciesAreErrors(t *testing.T) {
	for _, role := range []string{API, Worker} {
		if _, err := LoadWithDotEnv(role, ".env", nil); err == nil {
			t.Fatal("nil lookup accepted")
		}

		if _, err := LoadWithDotEnv(role, "", values(nil)); err == nil {
			t.Fatal("empty dotenv path accepted")
		}

		if _, err := Load(role, nil); err == nil {
			t.Fatal("nil lookup caused no validation error")
		}
	}
}

func TestEnvExampleUsesSupportedSettings(t *testing.T) {
	path := filepath.Join("..", "..", "..", ".env.example")
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(data, []byte("TRADING_REVIEW_DATABASE_URL=")) {
		t.Fatal("example file or mandatory setting is missing")
	}

	lookup := values(map[string]string{"TRADING_REVIEW_DATABASE_URL": "process-secret-url"})

	for _, role := range []string{API, Worker} {
		if _, err := LoadWithDotEnv(role, path, lookup); err != nil {
			t.Fatal("committed example does not configure both roles")
		}
	}

	if _, err := LoadWithDotEnv(API, path, values(nil)); err == nil {
		t.Fatal("example must require private database configuration")
	}
}

func FuzzDotEnvParser(f *testing.F) {
	for _, seed := range [][]byte{nil, []byte("A='value'"), []byte("A=\"line\\nvalue\""), []byte("A=x\nA=y"), {0, 255}} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, input []byte) {
		if len(input) > maxDotEnvBytes {
			t.Skip()
		}

		got, err := parseDotEnv(input)
		if err != nil && got != nil {
			t.Fatal("failed parse returned partial environment")
		}

		if err == nil {
			for key, value := range got {
				if !dotEnvKey(key) || bytes.IndexByte([]byte(value), 0) >= 0 {
					t.Fatal("successful parse returned invalid environment entry")
				}
			}
		}
	})
}
