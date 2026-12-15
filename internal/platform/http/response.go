package httpserver

import (
	"encoding/json"
	"net/http"
)

// writeJSON serializa payload como JSON com o status informado.
func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if payload == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(payload)
}

// statusRecorder captura status e bytes escritos para o log de acesso.
type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (r *statusRecorder) WriteHeader(status int) {
	if r.status != 0 {
		return
	}
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(data []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(data)
	r.bytes += n
	return n, err
}

// Flush repassa para o ResponseWriter original: sem isso, um handler que
// faz streaming (por exemplo a exportação CSV de pagamentos) não consegue
// descarregar bytes já corretos para o socket antes de abortar a conexão
// com panic(http.ErrAbortHandler) — eles ficam presos no buffer interno do
// http.Server e são descartados quando a conexão fecha (parecer r1, #270).
//
// Flush confirma implicitamente o status 200 no cliente quando chamado antes
// de qualquer WriteHeader explícito — exatamente como o net/http real faz.
// Sem registrar esse commit aqui, um WriteHeader(202) chamado depois do
// primeiro Flush() fica supérfluo no fio (o 200 já foi enviado) mas ainda
// seria gravado como 202 no log de acesso, divergindo do status realmente
// recebido pelo cliente (parecer r2, #270, P3).
func (r *statusRecorder) Flush() {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// FlushError implementa a interface interna que http.ResponseController.Flush
// procura primeiro (antes de http.Flusher). Sem isso, como statusRecorder já
// satisfaz http.Flusher (método Flush sem retorno de erro), o
// ResponseController nunca chega ao FlushError real da conexão por trás do
// http.Server — ele resolve para o Flush acima e qualquer falha de escrita no
// socket (ex.: timeout) é descartada, chegando como sucesso ao chamador
// (parecer r2, #335, P2). FlushError repassa para o ResponseWriter original
// via http.ResponseController, que localiza o FlushError/Flusher/Unwrap
// reais da resposta HTTP de verdade.
func (r *statusRecorder) FlushError() error {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return http.NewResponseController(r.ResponseWriter).Flush()
}

// Unwrap devolve o ResponseWriter original para http.ResponseController
// (usado por #335 para renovar o prazo de escrita por lote na exportação CSV
// de pagamentos). Sem isso, SetWriteDeadline/EnableFullDuplex etc. sempre
// falham com http.ErrNotSupported, porque o campo embutido é a interface
// http.ResponseWriter (só promove Header/Write/WriteHeader) e statusRecorder
// envolve toda rota via accessLog.
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}
