package finance

import (
	"net/http"
	"time"

	httpserver "github.com/alltomatos/amparius/internal/platform/http"
)

// lazyPaymentCSVWriter só confirma o status 200 e os headers de download no
// primeiro Write do serviço. Assim, erros anteriores ao streaming (por
// exemplo 503 FINANCE_SCOPE_UNAVAILABLE) ainda respondem o envelope JSON de
// erro; depois que o CSV começou, a resposta já está em curso.
type lazyPaymentCSVWriter struct {
	w           http.ResponseWriter
	started     bool
	filename    string
	generatedAt time.Time
}

func (l *lazyPaymentCSVWriter) writeHeaders() {
	header := l.w.Header()
	header.Set("Content-Type", "text/csv; charset=utf-8")
	header.Set("Content-Disposition", `attachment; filename="`+l.filename+`"`)
	header.Set("X-Export-Generated-At", l.generatedAt.UTC().Format(time.RFC3339Nano))
	header.Set("X-Content-Type-Options", "nosniff")
}

func (l *lazyPaymentCSVWriter) ensureStarted() {
	if l.started {
		return
	}
	l.writeHeaders()
	l.w.WriteHeader(http.StatusOK)
	l.started = true
}

func (l *lazyPaymentCSVWriter) Write(p []byte) (int, error) {
	l.ensureStarted()
	n, err := l.w.Write(p)
	// Descarrega cada escrita para o socket: sem isso, bytes já corretos do
	// CSV podem ficar presos no buffer interno do http.Server e nunca chegar
	// ao cliente quando a conexão é interrompida logo em seguida (abaixo).
	if flusher, ok := l.w.(http.Flusher); ok {
		flusher.Flush()
	}
	return n, err
}

// exportPaymentsCSV atende GET /v1/finance/payments/export.csv (#270, F2-4):
// mesmos filtros/escopo da lista de pagamentos, com streaming do CSV. Exige
// finance:read (aplicado na rota); filtros inválidos respondem 400 antes de
// qualquer escrita; falta de escopo responde 503 fail-closed.
func (h productionHandler) exportPaymentsCSV(w http.ResponseWriter, r *http.Request) {
	filter, err := parsePaymentExportFilter(r.URL.RawQuery)
	if err != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	generatedAt := time.Now().UTC()
	fileDate := generatedAt.In(saoPauloLocation).Format(paymentDateLayout)
	writer := &lazyPaymentCSVWriter{
		w:           w,
		filename:    "pagamentos-" + fileDate + ".csv",
		generatedAt: generatedAt,
	}
	if _, err := h.service.ExportPaymentsCSV(r.Context(), filter, writer, generatedAt); err != nil {
		if !writer.started {
			writeFinanceProductionServiceError(w, r, err)
			return
		}
		// O download já começou (BOM/cabeçalho/linhas escritos): terminar a
		// resposta normalmente produziria um chunked encoding válido, mas com
		// conteúdo incompleto, indistinguível de um export concluído com
		// sucesso para o cliente (parecer r1, bloqueante 2). Interromper a
		// conexão abruptamente faz o cliente receber um erro de leitura.
		//
		// A interrupção em si só sai pelo panic (sem envelope JSON); para não
		// perder a observabilidade dela (parecer r2, P2), anota a etapa num
		// código de cardinalidade finita no requestMeta compartilhado, que o
		// recoverer da plataforma lê para logar e medir antes de repassar o
		// panic.
		stage := "unknown"
		if s, ok := ExportAbortStageOf(err); ok {
			stage = string(s)
		}
		httpserver.SetAbortStage(r.Context(), stage)
		panic(http.ErrAbortHandler)
	}
	writer.ensureStarted()
}
