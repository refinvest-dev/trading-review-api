package logging

import (
	"io"
	"log"
	"log/slog"
)

func New(writer io.Writer, level slog.Level, role string) *slog.Logger {
	return slog.New(slog.NewJSONHandler(writer, &slog.HandlerOptions{Level: level})).With("role", role)
}

// HTTPErrorLog records occurrence only. net/http error text can include panic,
// request or dependency details, which are not an approved logging payload.
func HTTPErrorLog(logger *slog.Logger) *log.Logger { return log.New(httpErrors{logger: logger}, "", 0) }

type httpErrors struct{ logger *slog.Logger }

func (w httpErrors) Write(data []byte) (int, error) {
	w.logger.Error("http_server_error")
	return len(data), nil
}
