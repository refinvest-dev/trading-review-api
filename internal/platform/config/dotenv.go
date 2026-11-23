package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

const maxDotEnvBytes = 64 << 10

// LoadWithDotEnv overlays an optional file below explicitly present process values.
// It never mutates the process environment or expands variables/commands.
func LoadWithDotEnv(role, path string, lookup func(string) (string, bool)) (Config, error) {
	settings, err := ReadSettings(path, lookup)
	if err != nil {
		return Config{Role: role}, err
	}
	return settings.Runtime(role)
}

// dotEnvLookup preserves explicitly present process values, including empty ones.
// It reads once and never changes the process environment.
func dotEnvLookup(path string, lookup func(string) (string, bool)) (func(string) (string, bool), error) {
	if lookup == nil || path == "" {
		return nil, fmt.Errorf("dotenv path and environment lookup required")
	}

	fileValues, err := readDotEnv(path)
	if err != nil {
		return nil, err
	}

	return func(key string) (string, bool) {
		if value, present := lookup(key); present {
			return value, true
		}

		value, present := fileValues[key]
		return value, present
	}, nil
}

func readDotEnv(path string) (map[string]string, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("dotenv file open failed")
	}

	data, readErr := io.ReadAll(io.LimitReader(file, maxDotEnvBytes+1))
	closeErr := file.Close()
	if readErr != nil || closeErr != nil {
		return nil, fmt.Errorf("dotenv file read failed")
	}

	if len(data) > maxDotEnvBytes {
		return nil, fmt.Errorf("dotenv file exceeds size limit")
	}

	return parseDotEnv(data)
}

func parseDotEnv(data []byte) (map[string]string, error) {
	if !utf8.Valid(data) || strings.IndexByte(string(data), 0) >= 0 {
		return nil, fmt.Errorf("invalid dotenv encoding")
	}

	content := strings.TrimPrefix(string(data), "\uFEFF")
	content = strings.ReplaceAll(content, "\r\n", "\n")
	values := make(map[string]string)

	for index, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") || strings.HasPrefix(line, "export\t") {
			line = strings.TrimSpace(line[len("export"):])
		}

		key, raw, assignment := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		_, duplicate := values[key]
		value, valid := dotEnvValue(raw)
		if !assignment || !dotEnvKey(key) || duplicate || !valid {
			// Never include the line, key, value, path or an unsafe parser cause.
			return nil, fmt.Errorf("invalid dotenv assignment at line %d", index+1)
		}

		values[key] = value
	}

	return values, nil
}

func dotEnvKey(key string) bool {
	if key == "" {
		return false
	}

	for index, c := range key {
		if c != '_' && !(c >= 'A' && c <= 'Z') && !(c >= 'a' && c <= 'z') && !(index > 0 && c >= '0' && c <= '9') {
			return false
		}
	}

	return true
}

func dotEnvValue(raw string) (string, bool) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", true
	}

	quote := value[0]
	if quote != '\'' && quote != '"' {
		for index, c := range value {
			if c == '#' && (index == 0 || value[index-1] == ' ' || value[index-1] == '\t') {
				return strings.TrimSpace(value[:index]), true
			}
		}

		return value, true
	}

	var result strings.Builder

	for index := 1; index < len(value); index++ {
		c := value[index]
		if c == quote {
			tail := strings.TrimSpace(value[index+1:])
			return result.String(), tail == "" || strings.HasPrefix(tail, "#")
		}
		if quote == '"' && c == '\\' {
			index++
			if index == len(value) {
				return "", false
			}

			switch value[index] {
			case 'n':
				c = '\n'
			case 'r':
				c = '\r'
			case 't':
				c = '\t'
			case '"', '\\':
				c = value[index]
			default:
				return "", false
			}
		}

		result.WriteByte(c)
	}

	return "", false
}
