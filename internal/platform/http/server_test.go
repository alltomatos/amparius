package httpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/alltomatos/amparius/internal/platform/observability"
	"github.com/alltomatos/amparius/internal/platform/readiness"
	"github.com/google/uuid"
)

type serverGate struct {
	principal auth.Principal
}

func (g serverGate) Authenticate(_ context.Context, value string) (auth.Principal, error) {
	if value != "Bearer server-test-token" {
		return auth.Principal{}, auth.ErrInvalidBearer
	}
	return g.principal, nil
}

func (serverGate) Allows(auth.Principal, auth.Permission) bool { return true }

func newTestServer(t *testing.T) *Server {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	return New(logger)
}

type testReadinessDependency struct {
	name string
	err  error
}

func (d testReadinessDependency) Name() string                { return d.name }
func (d testReadinessDependency) Check(context.Context) error { return d.err }

func TestHealthzResponde200(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()

	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quer %d", rec.Code, http.StatusOK)
	}

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("corpo não é JSON válido: %v (%s)", err, rec.Body.String())
	}
	if body["status"] != "ok" {
		t.Fatalf("status do corpo = %q, quer %q", body["status"], "ok")
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
}

func TestReadyzResponde200(t *testing.T) {
	srv := New(slog.New(slog.NewJSONHandler(io.Discard, nil)), Options{
		Readiness: readiness.New([]readiness.Dependency{
			testReadinessDependency{name: "postgres"},
		}, time.Second),
	})
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec := httptest.NewRecorder()

	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quer %d", rec.Code, http.StatusOK)
	}
}

func TestReadyzResponde503QuandoDependenciaFalha(t *testing.T) {
	srv := New(slog.New(slog.NewJSONHandler(io.Discard, nil)), Options{
		Readiness: readiness.New([]readiness.Dependency{
			testReadinessDependency{name: "redis", err: errors.New("falha simulada")},
		}, time.Second),
	})
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, quer %d", rec.Code, http.StatusServiceUnavailable)
	}
	if !strings.Contains(rec.Body.String(), `"status":"not_ready"`) {
		t.Fatalf("corpo sem status not_ready: %s", rec.Body.String())
	}
}

func TestHealthzRejeitaMetodoNaoPermitido(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/healthz", nil)
	rec := httptest.NewRecorder()

	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, quer %d", rec.Code, http.StatusMethodNotAllowed)
	}
}

func TestRotaDesconhecidaResponde404(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/nao-existe", nil)
	rec := httptest.NewRecorder()

	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, quer %d", rec.Code, http.StatusNotFound)
	}
}

func TestRequestIDGeradoQuandoAusente(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()

	srv.Handler().ServeHTTP(rec, req)

	id := rec.Header().Get("X-Request-Id")
	if len(id) < 8 {
		t.Fatalf("X-Request-Id ausente ou curto: %q", id)
	}
}

func TestRequestIDRecebidoEPreservado(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("X-Request-Id", "abc123-def456")
	rec := httptest.NewRecorder()

	srv.Handler().ServeHTTP(rec, req)

	if got := rec.Header().Get("X-Request-Id"); got != "abc123-def456" {
		t.Fatalf("X-Request-Id = %q, quer %q", got, "abc123-def456")
	}
}

func TestTraceIDGeradoEPropagadoSemPII(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("Traceparent", "00-0123456789abcdef0123456789abcdef-0123456789abcdef-01")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if got := rec.Header().Get("X-Trace-Id"); got != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("trace-id propagado = %q", got)
	}

	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if got := rec.Header().Get("X-Trace-Id"); len(got) != 32 || got == strings.Repeat("0", 32) {
		t.Fatalf("trace-id gerado inválido = %q", got)
	}
}

func TestRecovererDevolve500(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	panicking := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("falha simulada")
	})
	handler := chain(panicking, requestID, accessLog(logger, observability.NewMetrics()), recoverer(logger, observability.NewMetrics()))

	req := httptest.NewRequest(http.MethodGet, "/boom", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, quer %d", rec.Code, http.StatusInternalServerError)
	}
	if strings.Contains(logs.String(), "falha simulada") || strings.Contains(logs.String(), `"path"`) {
		t.Fatalf("panic ou caminho bruto entrou no log: %s", logs.String())
	}
	if !strings.Contains(logs.String(), `"panic_type":"string"`) {
		t.Fatalf("tipo do panic ausente no log: %s", logs.String())
	}
}

// aguardaHandler encapsula um handler num canal fechado só depois que ele
// (e toda a cadeia de middlewares em volta dele) retorna, inclusive quando o
// retorno é por panic (http.ErrAbortHandler se propaga por cima do defer).
// Sem isso, ler logs.String() logo depois que http.Get devolve a resposta é
// uma leitura não sincronizada com a goroutine de conexão do httptest.Server:
// o retorno do cliente não é uma relação "happens-before" reconhecida pelo
// modelo de memória do Go para a escrita no bytes.Buffer, então a ordem só
// "funciona" a maior parte do tempo por sorte de agendamento (parecer r3 da
// #270: ~7 falhas em 100 execuções). O fechamento do canal, por ser uma
// operação de canal, estabelece essa relação de verdade.
func aguardaHandler(t *testing.T, next http.Handler) (http.Handler, func()) {
	t.Helper()
	done := make(chan struct{})
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		next.ServeHTTP(w, r)
	})
	wait := func() {
		t.Helper()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("handler não terminou de processar a requisição a tempo")
		}
	}
	return wrapped, wait
}

// TestRecovererRegistraInterrupcaoDeExportComEtapa cobre o item 1 do parecer r2
// da #270: uma interrupção depois que a resposta já começou (abort) precisa
// gerar exatamente um log e um incremento de métrica, com etapa de
// cardinalidade finita, através da cadeia real de middlewares. Usa um
// httptest.Server de verdade (não ResponseRecorder) porque o re-panic de
// http.ErrAbortHandler feito pelo recoverer só é absorvido pelo net/http.Server
// real — chamar ServeHTTP direto faria o panic escapar e derrubar o teste.
func TestRecovererRegistraInterrupcaoDeExportComEtapa(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	metrics := observability.NewMetrics()
	aborting := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("parcial"))
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		SetAbortStage(r.Context(), "query")
		panic(http.ErrAbortHandler)
	})
	mux := http.NewServeMux()
	mux.Handle("GET /export", aborting)
	chained := chain(mux, requestID, accessLog(logger, metrics), recoverer(logger, metrics))
	handler, wait := aguardaHandler(t, chained)

	srv := httptest.NewServer(handler)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/export")
	if err == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	wait()

	if !strings.Contains(logs.String(), `"http_export_aborted"`) {
		t.Fatalf("log de interrupção ausente: %s", logs.String())
	}
	if !strings.Contains(logs.String(), `"stage":"query"`) {
		t.Fatalf("etapa ausente no log de interrupção: %s", logs.String())
	}
	if !strings.Contains(logs.String(), `"route":"GET /export"`) {
		t.Fatalf("rota ausente no log de interrupção: %s", logs.String())
	}
	if strings.Contains(logs.String(), "parcial") {
		t.Fatalf("conteúdo do export vazou para o log: %s", logs.String())
	}

	var exposed bytes.Buffer
	if err := metrics.WritePrometheus(&exposed); err != nil {
		t.Fatalf("WritePrometheus: %v", err)
	}
	if !strings.Contains(exposed.String(), "amparius_http_export_aborted_total") {
		t.Fatalf("métrica de interrupção ausente: %s", exposed.String())
	}
	if !strings.Contains(exposed.String(), `stage="query"`) {
		t.Fatalf("label de etapa ausente na métrica: %s", exposed.String())
	}
}

// TestRecovererDevolve500 (acima) já cobre que um panic comum continua
// gerando 500 + log; este teste complementa confirmando que o accessLog não
// perde a linha normal (não-abort) nem o status 200 quando não há panic
// algum, servindo de regressão para o resto da cadeia depois da mudança de
// assinatura do recoverer.
func TestAccessLogRegistraRequisicaoNormalSemAbort(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	metrics := observability.NewMetrics()
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := chain(ok, requestID, accessLog(logger, metrics), recoverer(logger, metrics))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ok", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quer %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(logs.String(), `"http_request"`) {
		t.Fatalf("log de acesso normal ausente: %s", logs.String())
	}
	if strings.Contains(logs.String(), "http_export_aborted") {
		t.Fatalf("log de interrupção não deveria aparecer numa requisição normal: %s", logs.String())
	}
}

// TestStatusRecorderFlushAntesDeWriteHeaderFixaStatusNoWire cobre o item 3 do
// parecer r2 da #270: um Flush() antes de qualquer WriteHeader explícito
// confirma implicitamente o status 200 no cliente (comportamento real do
// net/http); o statusRecorder precisa espelhar esse commit, e um
// WriteHeader(202) chamado depois precisa ficar supérfluo no fio mas não
// pode fazer o log de acesso divergir do status realmente enviado.
func TestStatusRecorderFlushAntesDeWriteHeaderFixaStatusNoWire(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	metrics := observability.NewMetrics()
	flushThenWriteHeader := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		w.WriteHeader(http.StatusAccepted)
	})
	chained := chain(flushThenWriteHeader, requestID, accessLog(logger, metrics), recoverer(logger, metrics))
	handler, wait := aguardaHandler(t, chained)

	srv := httptest.NewServer(handler)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/flush-then-header")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	wait()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status no fio = %d, quer %d (Flush antes do WriteHeader já comitou 200)", resp.StatusCode, http.StatusOK)
	}
	if !strings.Contains(logs.String(), `"status":200`) {
		t.Fatalf("log de acesso não refletiu o status 200 realmente enviado: %s", logs.String())
	}
	if strings.Contains(logs.String(), `"status":202`) {
		t.Fatalf("log de acesso registrou 202, divergindo do status real enviado ao cliente: %s", logs.String())
	}
}

func TestAuthenticatedRouteRequiresGateAndComposesScope(t *testing.T) {
	tenantID, companyID := uuid.New(), uuid.New()
	srv := New(slog.New(slog.NewJSONHandler(io.Discard, nil)), Options{
		Authenticator: serverGate{principal: auth.Principal{
			Issuer: "https://issuer.test", Subject: "subject-1", TenantID: tenantID, CompanyID: companyID, MFAAuthenticated: true,
		}},
		AuthenticatedRoutes: []AuthenticatedRoute{{
			Pattern:    "GET /api/v1/context",
			Permission: auth.PermissionIdentityRead,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got, err := db.TenantFromContext(r.Context()); err != nil || got != tenantID {
					t.Errorf("tenant = %s/%v", got, err)
				}
				if got, err := db.CompanyFromContext(r.Context()); err != nil || got != companyID {
					t.Errorf("company = %s/%v", got, err)
				}
				w.WriteHeader(http.StatusNoContent)
			}),
		}},
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/context", nil)
	req.Header.Set("Authorization", "Bearer server-test-token")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status autenticado = %d, esperado 204", rec.Code)
	}

	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/context", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status sem credencial = %d, esperado 401", rec.Code)
	}

	// A ausência de uma implementação OIDC não abre a rota: o registro falha fechado.
	srv = New(slog.New(slog.NewJSONHandler(io.Discard, nil)), Options{
		AuthenticatedRoutes: []AuthenticatedRoute{{
			Pattern: "GET /api/v1/unconfigured", Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Fatal("rota sem autenticação não deveria alcançar o handler")
			}), Permission: auth.PermissionIdentityRead,
		}},
	})
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/unconfigured", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status sem gate = %d, esperado 503", rec.Code)
	}
}

func TestVersionExpoeApenasCommit(t *testing.T) {
	srv := newTestServer(t)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/version", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quer %d", rec.Code, http.StatusOK)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("corpo não é JSON válido: %v", err)
	}
	if len(body) != 1 || body["commit"] == "" {
		t.Fatalf("corpo = %v, quer só o campo commit", body)
	}
	post := httptest.NewRecorder()
	srv.Handler().ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/version", nil))
	if post.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, quer %d", post.Code, http.StatusMethodNotAllowed)
	}
}
