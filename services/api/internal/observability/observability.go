package observability

import (
	"bufio"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

var (
	secretPattern = regexp.MustCompile(`(?i)(sk_live_[a-z0-9]+|sk_test_[a-z0-9]+|whsec_[a-z0-9]+|xprv[1-9A-HJ-NP-Za-km-z]+|tprv[1-9A-HJ-NP-Za-km-z]+|bearer\s+[a-z0-9._-]+)`)
	requestIDRe   = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)
)

// RedactSecrets masks sensitive tokens, API secrets, webhook secrets, and private keys before logging.
func RedactSecrets(input string) string {
	return secretPattern.ReplaceAllStringFunc(input, func(match string) string {
		if len(match) <= 10 {
			return "[REDACTED]"
		}
		return match[:6] + "...[REDACTED]"
	})
}

func newRedactingJSONHandler(out *os.File) slog.Handler {
	return slog.NewJSONHandler(out, &slog.HandlerOptions{
		Level: slog.LevelInfo,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Value.Kind() == slog.KindString {
				a.Value = slog.StringValue(RedactSecrets(a.Value.String()))
			}
			return a
		},
	})
}

func NewLogger(serviceName, network string) *slog.Logger {
	handler := newRedactingJSONHandler(os.Stdout)
	logger := slog.New(handler).With(
		slog.String("service", serviceName),
		slog.String("network", network),
	)
	slog.SetDefault(logger)
	return logger
}

// InitTracer configures an OpenTelemetry TracerProvider ready for OTLP export.
func InitTracer(serviceName, otlpEndpoint string) (func(context.Context) error, error) {
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
	)
	otel.SetTracerProvider(tp)
	_ = otlpEndpoint // Hook point for OTLP gRPC/HTTP exporter when collector is attached
	_ = serviceName
	return tp.Shutdown, nil
}

type ctxKey int

const requestIDKey ctxKey = 1

func RequestIDFromContext(ctx context.Context) string {
	if val, ok := ctx.Value(requestIDKey).(string); ok {
		return val
	}
	return ""
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Flush() {
	if fl, ok := sr.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

func (sr *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if hj, ok := sr.ResponseWriter.(http.Hijacker); ok {
		return hj.Hijack()
	}
	return nil, nil, errors.New("response writer does not support hijacking")
}

func (sr *statusRecorder) Unwrap() http.ResponseWriter {
	return sr.ResponseWriter
}

func HTTPMiddleware(logger *slog.Logger) func(http.Handler) http.Handler {
	tracer := otel.Tracer("btc-gateway/http")
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reqID := strings.TrimSpace(r.Header.Get("X-Request-ID"))
			if !requestIDRe.MatchString(reqID) {
				reqID = uuid.NewString()
			}
			w.Header().Set("X-Request-ID", reqID)

			ctx := context.WithValue(r.Context(), requestIDKey, reqID)
			ctx, span := tracer.Start(ctx, r.Method+" "+r.URL.Path, trace.WithAttributes(
				attribute.String("http.method", r.Method),
				attribute.String("http.target", r.URL.Path),
				attribute.String("request.id", reqID),
			))
			defer span.End()

			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			start := time.Now()
			next.ServeHTTP(rec, r.WithContext(ctx))

			logger.Info("http_request",
				slog.String("request_id", reqID),
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", rec.status),
				slog.Int64("duration_ms", time.Since(start).Milliseconds()),
			)
		})
	}
}
