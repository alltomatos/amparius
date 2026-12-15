package finance_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/google/uuid"
)

// paymentExportPacedFake simula um serviço que entrega o CSV em vários lotes
// (#335, follow-up da #270): cada chamada a w.Write corresponde a um lote, e é
// exatamente aí que o handler HTTP renova o prazo de escrita da conexão. O
// resultado final (sucesso ou o erro vindo do Write) chega por um canal para
// o teste poder esperar sem sondar.
type paymentExportPacedFake struct {
	finance.FinanceOperationalService
	chunks [][]byte
	done   chan error
}

func (s *paymentExportPacedFake) ExportPaymentsCSV(_ context.Context, _ finance.PaymentListFilter, w io.Writer, _ time.Time) (int64, error) {
	for _, chunk := range s.chunks {
		if _, err := w.Write(chunk); err != nil {
			s.done <- err
			return 0, err
		}
	}
	s.done <- nil
	return int64(len(s.chunks)), nil
}

// singleConnListener entrega uma única conexão já pronta (lado servidor de um
// net.Pipe) a um http.Server. Diferente de uma conexão TCP real, net.Pipe é
// síncrona: Write só retorna quando o lado oposto consome os mesmos bytes via
// Read, o que dá controle determinístico sobre o ritmo do "leitor" sem
// depender de buffers de socket do SO (não reproduzível de forma confiável
// num teste de unidade).
type singleConnListener struct {
	conn   net.Conn
	once   sync.Once
	closed chan struct{}
}

func newSingleConnListener(conn net.Conn) *singleConnListener {
	return &singleConnListener{conn: conn, closed: make(chan struct{})}
}

func (l *singleConnListener) Accept() (net.Conn, error) {
	var c net.Conn
	l.once.Do(func() { c = l.conn })
	if c != nil {
		return c, nil
	}
	<-l.closed
	return nil, errors.New("singleConnListener: encerrado")
}

func (l *singleConnListener) Close() error {
	select {
	case <-l.closed:
	default:
		close(l.closed)
	}
	return nil
}

func (l *singleConnListener) Addr() net.Addr { return pipeAddr{} }

type pipeAddr struct{}

func (pipeAddr) Network() string { return "pipe" }
func (pipeAddr) String() string  { return "pipe" }

func financeExportWriteDeadlineServer(t *testing.T, service finance.FinanceOperationalService, writeTimeout time.Duration) (clientConn net.Conn, cleanup func()) {
	t.Helper()
	tenantID, userID := uuid.New(), uuid.New()
	owner := cashTestPrincipal(tenantID, userID, "owner")
	handler := cashTestHandler(service, cashTestGate{"Bearer owner": owner})

	serverConn, client := net.Pipe()
	ln := newSingleConnListener(serverConn)
	srv := &http.Server{Handler: handler, WriteTimeout: writeTimeout}
	go func() { _ = srv.Serve(ln) }()

	go func() {
		req, err := http.NewRequest(http.MethodGet, "http://pipe/v1/finance/payments/export.csv", nil)
		if err != nil {
			return
		}
		req.Header.Set("Authorization", "Bearer owner")
		_ = req.Write(client)
	}()

	cleanup = func() {
		_ = srv.Close()
		_ = ln.Close()
		_ = client.Close()
	}
	return client, cleanup
}

// throttledReadConn força leituras pequenas e pausadas sobre uma conexão já
// aberta, para controlar com precisão quanto tempo o "cliente" leva para
// drenar a resposta — sem isso, bufio.Reader/http.ReadResponse puxariam
// tudo de uma vez do net.Pipe e nenhum WriteTimeout seria exercitado.
type throttledReadConn struct {
	net.Conn
	readSize int
	pause    time.Duration
}

func (t *throttledReadConn) Read(p []byte) (int, error) {
	if len(p) > t.readSize {
		p = p[:t.readSize]
	}
	n, err := t.Conn.Read(p)
	time.Sleep(t.pause)
	return n, err
}

// TestFinancePaymentExportWriteDeadlineRenovaPorLote prova o item 3 do
// parecer #335 (r1 já tinha reprovado o item 1 da própria fatia #270): um
// leitor lento mas progressivo — mais devagar que o WriteTimeout do servidor
// de teste, mas renovado a cada lote via SetWriteDeadline/ResponseController
// — não deve ser cortado. O WriteTimeout aqui é deliberadamente CURTO (bem
// menor que o tempo total de leitura): se a renovação por lote não
// acontecesse, o prazo fixo desde o início da requisição já teria estourado
// muito antes do fim do download, e o teste falharia — é essa dependência
// real que faltava (parecer, achado 3: com 60s o teste passava com ou sem a
// renovação).
func TestFinancePaymentExportWriteDeadlineRenovaPorLote(t *testing.T) {
	const writeTimeout = 2 * time.Second
	chunk := make([]byte, 2000)
	for i := range chunk {
		chunk[i] = 'a'
	}
	fake := &paymentExportPacedFake{
		chunks: [][]byte{chunk, chunk, chunk},
		done:   make(chan error, 1),
	}
	client, cleanup := financeExportWriteDeadlineServer(t, fake, writeTimeout)
	defer cleanup()

	// Drena a resposta via http.ReadResponse de verdade (não leitura bruta de
	// bytes) para poder comparar o corpo recebido byte a byte com o esperado
	// (parecer, achado 3: "a observação do leitor não é uma asserção"), com
	// leituras de 64 bytes pausadas em 200ms: 6000 bytes de corpo levam ~19s
	// no total, acima não só do writeTimeout de 2s como também dos 15s da
	// janela fixa que ensureStarted arma uma única vez — por isso o controle
	// negativo (renovação por lote desativada) tem que falhar: sem renovar a
	// cada Write, a mesma janela de 15s do primeiro armamento vence antes do
	// fim da leitura.
	// A leitura do corpo tem que acontecer na MESMA goroutine, logo após o
	// ReadResponse, e não só depois de esperar fake.done: como net.Pipe não
	// tem buffer, a escrita do servidor só progride quando alguém drena o
	// corpo — esperar fake.done antes de ler o corpo é um impasse (ninguém
	// lê enquanto o servidor espera um leitor).
	throttled := &throttledReadConn{Conn: client, readSize: 64, pause: 200 * time.Millisecond}
	type readResult struct {
		body []byte
		err  error
	}
	bodyCh := make(chan readResult, 1)
	go func() {
		resp, err := http.ReadResponse(bufio.NewReader(throttled), nil)
		if err != nil {
			bodyCh <- readResult{err: err}
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		bodyCh <- readResult{body: body, err: err}
	}()

	select {
	case err := <-fake.done:
		if err != nil {
			t.Fatalf("export com leitor lento-progressivo deveria concluir, obteve erro: %v (%T) timeout=%v deadlineExceeded=%v canceled=%v",
				err, err, func() bool { ne, ok := err.(net.Error); return ok && ne.Timeout() }(),
				errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled))
		}
	case <-time.After(30 * time.Second):
		t.Fatal("export com leitor lento-progressivo não concluiu a tempo")
	}

	select {
	case res := <-bodyCh:
		if res.err != nil {
			t.Fatalf("ler a resposta HTTP falhou: %v", res.err)
		}
		want := strings.Repeat(string(chunk), 3)
		if string(res.body) != want {
			t.Fatalf("corpo do CSV incompleto/incorreto: %d bytes recebidos, %d esperados", len(res.body), len(want))
		}
	case <-time.After(30 * time.Second):
		t.Fatal("leitura completa da resposta HTTP não terminou a tempo")
	}
}

// TestFinancePaymentExportWriteDeadlineRespeitaTetoTotal prova o item 1 do
// parecer #335: o teto total (paymentExportMaxDuration) tem que limitar de
// fato uma escrita já bloqueada, não só o WriteTimeout por lote (15s). Sem o
// clamp em renewWriteDeadline, uma escrita bloqueada perto do fim do teto
// total ultrapassava-o em até 15s (achado 1). Usa uma janela de teto bem mais
// curta que paymentExportWriteDeadline (via SetPaymentExportMaxDurationForTest)
// para comprovar isso sem esperar os 5 minutos reais de produção nem os 15s
// do caso sem clamp.
func TestFinancePaymentExportWriteDeadlineRespeitaTetoTotal(t *testing.T) {
	const budget = 700 * time.Millisecond
	restore := finance.SetPaymentExportMaxDurationForTest(budget)
	defer restore()

	// WriteTimeout do servidor de teste propositalmente alto e irrelevante:
	// quem deve cortar a escrita bloqueada aqui é só o teto total clampado,
	// não o WriteTimeout fixo nem a janela de 15s por lote.
	const writeTimeout = 60 * time.Second
	chunk := make([]byte, 8192)
	for i := range chunk {
		chunk[i] = 'c'
	}
	fake := &paymentExportPacedFake{chunks: [][]byte{chunk}, done: make(chan error, 1)}
	client, cleanup := financeExportWriteDeadlineServer(t, fake, writeTimeout)
	defer cleanup()

	start := time.Now()
	go func() {
		buf := make([]byte, 4096)
		_, _ = client.Read(buf)
		small := make([]byte, 64)
		_, _ = io.ReadFull(client, small)
		// Leitor para de vez: a escrita do lote fica bloqueada até o teto total.
	}()

	select {
	case err := <-fake.done:
		elapsed := time.Since(start)
		if err == nil {
			t.Fatal("export com leitor parado e teto curto deveria falhar, concluiu com sucesso")
		}
		if elapsed >= 15*time.Second {
			t.Fatalf("escrita bloqueada terminou em %s, não respeitou o teto total de %s (sem o clamp, levaria ~15s)", elapsed, budget)
		}
		if elapsed < budget/2 {
			t.Fatalf("escrita bloqueada terminou cedo demais (%s) para um teto de %s", elapsed, budget)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("export com leitor parado e teto curto deveria falhar bem antes de 5s")
	}
}

// TestFinancePaymentExportWriteDeadlineCortaLeitorParado prova que a proteção
// original contra conexão pendurada continua valendo: se o leitor para de
// progredir, a escrita do lote corrente estoura paymentExportWriteDeadline
// (produção, 15s — sem nova renovação possível, porque ela só acontece no
// próximo lote) e o serviço recebe o erro, disparando o abort existente
// (log/métrica preservados). O WriteTimeout do http.Server de teste é
// propositalmente alto (60s): quem corta a conexão aqui é só o mecanismo de
// renovação por lote, não o timeout fixo do servidor.
func TestFinancePaymentExportWriteDeadlineCortaLeitorParado(t *testing.T) {
	const writeTimeout = 60 * time.Second
	chunk := make([]byte, 8192)
	for i := range chunk {
		chunk[i] = 'b'
	}
	fake := &paymentExportPacedFake{
		chunks: [][]byte{chunk},
		done:   make(chan error, 1),
	}
	client, cleanup := financeExportWriteDeadlineServer(t, fake, writeTimeout)
	defer cleanup()

	go func() {
		buf := make([]byte, 4096)
		_, _ = client.Read(buf)
		// Lê só uma pequena fração do lote e para de ler de vez: sem consumo,
		// o Write/Flush do handler fica bloqueado no socket até o
		// WriteTimeout estourar.
		small := make([]byte, 64)
		_, _ = io.ReadFull(client, small)
	}()

	select {
	case err := <-fake.done:
		if err == nil {
			t.Fatal("export com leitor parado deveria falhar por timeout de escrita, concluiu com sucesso")
		}
	case <-time.After(25 * time.Second):
		t.Fatal("export com leitor parado deveria falhar pouco depois de paymentExportWriteDeadline (15s), não terminou")
	}
}
