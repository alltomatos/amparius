package finance

import (
	"context"
	"net/http"
	"time"

	httpserver "github.com/alltomatos/amparius/internal/platform/http"
)

// paymentExportWriteDeadline é a janela renovada a cada lote escrito no CSV
// (#335, follow-up da #270): o mesmo valor do WriteTimeout global do servidor
// (cmd/api/main.go), mas reiniciado a cada Write/Flush em vez de fixo desde o
// início da requisição. Assim um leitor lento-porém-progressivo (ex.: rede
// fraca, ~100 mil linhas/~33 MB) não é cortado só porque o export total passa
// de 15 s, mas um leitor parado continua sendo cortado em até essa janela sem
// progresso — a proteção original contra conexão pendurada não muda.
const paymentExportWriteDeadline = 15 * time.Second

// paymentExportMaxDuration é o teto total documentado do export, independente
// de quão rápido o leitor consome: sem um teto, a renovação por lote
// removeria qualquer limite de tempo de uma exportação muito grande ou de uma
// consulta patologicamente lenta. Generoso o bastante para ~100 mil linhas
// (hml mediu corte artificial em ~15 s/~93,8 mil linhas só por causa do
// WriteTimeout fixo) com folga para volumes maiores.
//
// var (não const) só para o teste do item 1 do parecer #335 poder substituir
// por uma janela curta (SetPaymentExportMaxDurationForTest) e comprovar o
// clamp sem esperar 5 minutos reais; produção nunca chama o setter.
var paymentExportMaxDuration = 5 * time.Minute

// SetPaymentExportMaxDurationForTest substitui paymentExportMaxDuration só
// para teste (parecer #335, P2 bloqueante 1) e devolve uma função que
// restaura o valor de produção.
func SetPaymentExportMaxDurationForTest(d time.Duration) (restore func()) {
	previous := paymentExportMaxDuration
	paymentExportMaxDuration = d
	return func() { paymentExportMaxDuration = previous }
}

// lazyPaymentCSVWriter só confirma o status 200 e os headers de download no
// primeiro Write do serviço. Assim, erros anteriores ao streaming (por
// exemplo 503 FINANCE_SCOPE_UNAVAILABLE) ainda respondem o envelope JSON de
// erro; depois que o CSV começou, a resposta já está em curso.
type lazyPaymentCSVWriter struct {
	w           http.ResponseWriter
	rc          *http.ResponseController
	ctx         context.Context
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

// renewWriteDeadline estende o prazo de escrita da conexão a partir de agora,
// substituindo o WriteTimeout fixo do http.Server (que contaria desde o
// início da requisição) só para esta rota, via http.ResponseController. O
// erro é ignorado de propósito: http.ErrNotSupported é o único valor
// possível aqui (ResponseWriter subjacente sem suporte, como em testes com
// httptest.ResponseRecorder), e nesse caso não há conexão real para ajustar.
//
// O prazo da janela (agora+15s) é sempre limitado (clamp) pelo prazo do
// contexto do export (paymentExportMaxDuration, ou menor em teste): sem isso,
// uma escrita bloqueada perto do vencimento do teto total poderia ultrapassá-
// lo em até 15s, porque o socket nunca saberia do prazo do contexto (parecer
// #335, P2 bloqueante 1).
func (l *lazyPaymentCSVWriter) renewWriteDeadline() {
	deadline := time.Now().Add(paymentExportWriteDeadline)
	if ctxDeadline, ok := l.ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	_ = l.rc.SetWriteDeadline(deadline)
}

func (l *lazyPaymentCSVWriter) ensureStarted() {
	if l.started {
		return
	}
	l.renewWriteDeadline()
	l.writeHeaders()
	l.w.WriteHeader(http.StatusOK)
	l.started = true
}

func (l *lazyPaymentCSVWriter) Write(p []byte) (int, error) {
	l.ensureStarted()
	// Verifica o contexto entre lotes (parecer #335, P2 bloqueante 1): se o
	// teto total já venceu, nem tenta a próxima escrita.
	if err := l.ctx.Err(); err != nil {
		return 0, err
	}
	l.renewWriteDeadline()
	n, err := l.w.Write(p)
	// Descarrega cada escrita para o socket por http.ResponseController.Flush
	// (não http.Flusher.Flush, que não devolve erro): sem isso, bytes já
	// corretos do CSV podem ficar presos no buffer interno do http.Server e
	// nunca chegar ao cliente quando a conexão é interrompida logo em
	// seguida (abaixo), e uma escrita que só estoura o prazo dentro do flush
	// (não do Write direto, por causa do buffer interno do chunkWriter)
	// ficaria mascarada como sucesso — a falha só apareceria bem mais tarde,
	// na etapa de auditoria, classificada erradamente como stage=audit em
	// vez de stage=flush (parecer #335, P2 bloqueante 2).
	if err == nil {
		err = l.rc.Flush()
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
	// Teto total documentado (paymentExportMaxDuration): a renovação do prazo
	// de escrita a cada lote remove o limite herdado do WriteTimeout fixo do
	// servidor, então o export precisa de um limite próprio e explícito,
	// independente da velocidade do leitor.
	ctx, cancel := context.WithTimeout(r.Context(), paymentExportMaxDuration)
	defer cancel()
	writer := &lazyPaymentCSVWriter{
		w:           w,
		rc:          http.NewResponseController(w),
		ctx:         ctx,
		filename:    "pagamentos-" + fileDate + ".csv",
		generatedAt: generatedAt,
	}
	if _, err := h.service.ExportPaymentsCSV(ctx, filter, writer, generatedAt); err != nil {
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
