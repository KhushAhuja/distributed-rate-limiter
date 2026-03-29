package middleware

import (
	"net/http"
	"time"

	"github.com/rs/zerolog"
)

type responseCapture struct {
	http.ResponseWriter
	statusCode int
	size       int
}

func newResponseCapture(w http.ResponseWriter) *responseCapture {
	return &responseCapture{ResponseWriter: w, statusCode: http.StatusOK}
}

func (rc *responseCapture) WriteHeader(code int) {
	rc.statusCode = code
	rc.ResponseWriter.WriteHeader(code)
}

func (rc *responseCapture) Write(b []byte) (int, error) {
	n, err := rc.ResponseWriter.Write(b)
	rc.size += n
	return n, err
}

type LoggingMiddleware struct {
	logger zerolog.Logger
}

func NewLogging(logger zerolog.Logger) *LoggingMiddleware {
	return &LoggingMiddleware{
		logger: logger.With().Str("component", "middleware.access_log").Logger(),
	}
}

func (m *LoggingMiddleware) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		capture := newResponseCapture(w)

		next.ServeHTTP(capture, r)

		elapsed := time.Since(start)

		event := m.logger.Info()
		if capture.statusCode >= 500 {
			event = m.logger.Error()
		} else if capture.statusCode >= 400 {
			event = m.logger.Warn()
		}

		event.
			Str("method", r.Method).
			Str("path", r.URL.Path).
			Str("query", r.URL.RawQuery).
			Int("status", capture.statusCode).
			Int("response_bytes", capture.size).
			Dur("latency", elapsed).
			Str("remote_addr", r.RemoteAddr).
			Str("user_agent", r.UserAgent()).
			Msg("request")
	})
}
