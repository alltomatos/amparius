package httpserver

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/alltomatos/amparius/internal/platform/observability"
)

// RequestIDFromContext devolve o request-id (correlation id) do contexto.
func RequestIDFromContext(ctx context.Context) string {
	return observability.CorrelationIDFromContext(ctx)
}

// middleware é o formato padrão de encadeamento.
type middleware func(http.Handler) http.Handler

// chain aplica os middlewares na ordem informada, do mais externo ao mais interno.
func chain(next http.Handler, middlewares ...middleware) http.Handler {
	for i := len(middlewares) - 1; i >= 0; i-- {
		next = middlewares[i](next)
	}
	return next
}

// requestID propaga o X-Request-Id recebido (quando válido) ou gera um novo.
func requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get("X-Request-Id"))
		if !validRequestID(id) {
			id = newRequestID()
		}
		w.Header().Set("X-Request-Id", id)
		ctx := observability.WithCorrelationID(r.Context(), id)
		traceID := traceIDFromHeader(r.Header.Get("Traceparent"))
		if traceID == "" {
			traceID = observability.NewTraceID()
		}
		w.Header().Set("X-Trace-Id", traceID)
		ctx = observability.WithTraceID(ctx, traceID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// accessLog registra uma linha estruturada por requisição.
// Não registra IP, query string ou caminho bruto para não vazar dado pessoal:
// a rota sai como template do ServeMux (Request.Pattern), e o tenant é o
// identificador opaco, nunca PII. Também alimenta o histograma de duração por
// rota/método/status (cartão H3NKEMrq).
func accessLog(logger *slog.Logger, metrics *observability.Metrics) middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			recorder := &statusRecorder{ResponseWriter: w}
			meta := &requestMeta{}
			r = r.WithContext(withRequestMeta(r.Context(), meta))

			next.ServeHTTP(recorder, r)

			status := recorder.status
			if status == 0 {
				status = http.StatusOK
			}
			route := meta.route
			if route == "" {
				route = "unmatched"
			}
			elapsed := time.Since(start)
			logger.LogAttrs(r.Context(), slog.LevelInfo, "http_request",
				slog.String("method", r.Method),
				slog.String("route", route),
				slog.Int("status", status),
				slog.Int("bytes", recorder.bytes),
				slog.Int64("duration_ms", elapsed.Milliseconds()),
				slog.String("tenant_id", meta.tenantID),
				slog.String("request_id", RequestIDFromContext(r.Context())),
				slog.String("trace_id", observability.TraceIDFromContext(r.Context())),
			)
			metrics.Observe("amparius_http_request_duration_seconds", observability.Labels{
				"route": route, "method": r.Method, "status": strconv.Itoa(status),
			}, elapsed.Seconds())
		})
	}
}

// requestMeta é preenchido dentro da rota (depois da autenticação, quando
// houver) para o log externo da requisição informar template de rota e tenant.
type requestMeta struct {
	route    string
	tenantID string
}

type requestMetaKey struct{}

func withRequestMeta(ctx context.Context, meta *requestMeta) context.Context {
	return context.WithValue(ctx, requestMetaKey{}, meta)
}

func requestMetaFrom(ctx context.Context) *requestMeta {
	meta, _ := ctx.Value(requestMetaKey{}).(*requestMeta)
	return meta
}

// observeRoute roda dentro da rota registrada: lê o template do ServeMux e o
// tenant já resolvido pela autenticação. Sem tenant (rota pública) o campo
// fica vazio; a rota continua sendo o template, nunca a URL crua.
func observeRoute(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if meta := requestMetaFrom(r.Context()); meta != nil {
			meta.route = r.Pattern
			if tenantID, err := db.TenantFromContext(r.Context()); err == nil {
				meta.tenantID = tenantID.String()
			}
		}
		next.ServeHTTP(w, r)
	})
}

func traceIDFromHeader(value string) string {
	parts := strings.Split(strings.TrimSpace(value), "-")
	if len(parts) != 4 || parts[0] != "00" || len(parts[1]) != 32 || len(parts[2]) != 16 || parts[3] == "00" {
		return ""
	}
	for _, part := range parts[1:3] {
		if !validHex(part) || strings.Trim(part, "0") == "" {
			return ""
		}
	}
	return strings.ToLower(parts[1])
}

func validHex(value string) bool {
	for _, r := range value {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return true
}

// recoverer impede que um panic derrube o processo e devolve 500.
func recoverer(logger *slog.Logger) middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				recovered := recover()
				if recovered == nil {
					return
				}
				logger.LogAttrs(r.Context(), slog.LevelError, "http_panic",
					slog.String("panic_type", fmt.Sprintf("%T", recovered)),
					slog.String("request_id", RequestIDFromContext(r.Context())),
					slog.String("trace_id", observability.TraceIDFromContext(r.Context())),
				)
				writeJSON(w, http.StatusInternalServerError, map[string]string{
					"status": "error",
					"error":  "erro interno",
				})
			}()
			next.ServeHTTP(w, r)
		})
	}
}

func newRequestID() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("req-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw[:])
}

func validRequestID(id string) bool {
	if len(id) < 8 || len(id) > 128 {
		return false
	}
	for _, ch := range id {
		switch {
		case ch >= 'a' && ch <= 'z',
			ch >= 'A' && ch <= 'Z',
			ch >= '0' && ch <= '9',
			ch == '-', ch == '_', ch == '.':
		default:
			return false
		}
	}
	return true
}
