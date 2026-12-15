package httpserver

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/platform/observability"
)

// pipeOnlyListener entrega uma única conexão (lado servidor de um net.Pipe) a
// um http.Server. net.Pipe não tem buffer: Write só retorna quando o lado
// oposto lê os mesmos bytes — isso é o que torna determinístico o travamento
// que este teste precisa provocar (TCP real, mesmo via httptest.NewServer,
// teria o lote amortecido pelo buffer de recepção do kernel mesmo sem leitura
// da aplicação, mascarando o problema — foi exatamente essa a falha do
// primeiro reteste da #335).
type pipeOnlyListener struct {
	conn   net.Conn
	once   sync.Once
	closed chan struct{}
}

func newPipeOnlyListener(conn net.Conn) *pipeOnlyListener {
	return &pipeOnlyListener{conn: conn, closed: make(chan struct{})}
}

func (l *pipeOnlyListener) Accept() (net.Conn, error) {
	var c net.Conn
	l.once.Do(func() { c = l.conn })
	if c != nil {
		return c, nil
	}
	<-l.closed
	return nil, errors.New("pipeOnlyListener: encerrado")
}

func (l *pipeOnlyListener) Close() error {
	select {
	case <-l.closed:
	default:
		close(l.closed)
	}
	return nil
}

func (l *pipeOnlyListener) Addr() net.Addr { return pipeOnlyAddr{} }

type pipeOnlyAddr struct{}

func (pipeOnlyAddr) Network() string { return "pipe" }
func (pipeOnlyAddr) String() string  { return "pipe" }

// TestStatusRecorderFlushErrorPropagaFalhaDeSocketBloqueado prova o item 1
// do parecer r2 da #335: o statusRecorder (usado por accessLog em toda rota,
// inclusive a exportação CSV) tem que propagar pelo FlushError() o erro real
// de uma descarga bloqueada, não apenas satisfazer http.Flusher (que não
// devolve erro). http.ResponseController resolve FlushError antes de
// Flusher: sem o método FlushError no recorder, a resolução para no Flusher
// do próprio recorder e NUNCA chega ao FlushError real da conexão por trás
// do http.Server — qualquer falha de escrita no socket (ex.: timeout) é
// descartada, chegando como sucesso (erro nil) a quem chamou
// ResponseController.Flush(), mesmo que o byte nunca tenha saído para o fio.
//
// O handler escreve UM único lote (sem nada depois, análogo à última escrita
// do CSV antes da auditoria — o cenário do achado do parecer r2 "cujo erro
// hoje é rotulado como unknown... exercitar também a perda na descarga
// inicial") e devolve pelo canal o erro exato que
// http.NewResponseController(w).Flush() devolveu, sem nenhuma outra escrita
// HTTP para "pegar" o erro por acidente.
func TestStatusRecorderFlushErrorPropagaFalhaDeSocketBloqueado(t *testing.T) {
	const writeTimeout = 1 * time.Second
	flushErrCh := make(chan error, 1)

	handler := accessLog(slog.New(slog.DiscardHandler), observability.NewMetrics())(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		_ = rc.SetWriteDeadline(time.Now().Add(writeTimeout))
		// Lote pequeno de propósito (bem menor que o buffer interno/bufio do
		// http.Server): a própria chamada a Write() tem que retornar sem
		// tocar o socket, ficando só no buffer — é o Flush() explícito logo
		// depois que precisa, sozinho, tocar o socket de verdade e bloquear
		// até o write deadline. Isso isola exatamente o caminho do achado do
		// parecer r2 (ex.: BOM/cabeçalho do CSV, poucos bytes).
		if _, err := w.Write([]byte("abc")); err != nil {
			flushErrCh <- err
			return
		}
		flushErrCh <- rc.Flush()
	}))

	serverConn, client := net.Pipe()
	defer client.Close()
	ln := newPipeOnlyListener(serverConn)
	srv := &http.Server{Handler: handler}
	go func() { _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close(); _ = ln.Close() }()

	go func() {
		req, err := http.NewRequest(http.MethodGet, "http://pipe/qualquer", nil)
		if err != nil {
			return
		}
		_ = req.Write(client)
		// Nenhuma leitura da resposta: o leitor fica parado de propósito,
		// para que a escrita/flush do servidor bloqueie até o write deadline.
	}()

	select {
	case err := <-flushErrCh:
		if err == nil {
			t.Fatal("escrita/flush bloqueada deveria retornar erro de timeout, obteve nil (falha engolida)")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("handler não retornou a tempo (escrita/flush deveria estourar o write deadline de 1s)")
	}
}
