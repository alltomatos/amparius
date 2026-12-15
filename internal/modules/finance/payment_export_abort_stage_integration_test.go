package finance_test

import (
	"bufio"
	"bytes"
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestFinancePaymentExportAbortStageFlushPostgres prova o item 2 do parecer
// #335: uma falha de escrita/flush no meio do export (leitor parado) tem que
// ser classificada como stage=flush na telemetria (log + métrica), não como
// stage=audit. Usa o repositório real (não um fake) para exercitar
// payment_export.go de ponta a ponta: é só assim que a interrupção passa
// pelos mesmos newExportAbortedError(ExportAbortStageFlush, ...) do código de
// produção.
func TestFinancePaymentExportAbortStageFlushPostgres(t *testing.T) {
	dsn, adminDSN := os.Getenv("AMPA_TEST_POSTGRES_DSN"), os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if dsn == "" || adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN e AMPA_TEST_POSTGRES_ADMIN_DSN são necessários")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	repo, err := finance.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}

	tenantID := uuid.Must(uuid.NewV7())
	admin, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := admin.Ping(ctx); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	if _, err := admin.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,$4,$5)`,
		tenantID, "EXP335FLUSH "+tenantID.String(), "exp335flush-"+tenantID.String(), "economic_group", "active"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		statements := []string{
			"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
			"ALTER TABLE finance.settlement DISABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
		}
		for _, s := range statements {
			_, _ = admin.Exec(cleanupCtx, s)
		}
		for _, s := range []string{
			"DELETE FROM audit.log WHERE tenant_id=$1",
			"DELETE FROM finance.settlement WHERE tenant_id=$1",
			"DELETE FROM finance.payment WHERE tenant_id=$1",
			"DELETE FROM finance.installment WHERE tenant_id=$1",
			"DELETE FROM finance.title WHERE tenant_id=$1",
			"DELETE FROM identity.tenant WHERE id=$1",
		} {
			if _, err := admin.Exec(cleanupCtx, s, tenantID); err != nil {
				t.Errorf("cleanup %q: %v", s, err)
			}
		}
		for _, s := range []string{
			"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
			"ALTER TABLE finance.settlement ENABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
		} {
			_, _ = admin.Exec(cleanupCtx, s)
		}
	})

	tenantCtx := platformauth.WithFinanceScope(db.WithTenant(ctx, tenantID), platformauth.FinanceCompanyScope{Global: true})
	title, err := repo.CreateTitle(tenantCtx, finance.Title{Direction: "receivable", AmountCents: 15000,
		DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	installment, err := repo.CreateInstallment(tenantCtx, finance.Installment{TitleID: title.ID, Number: 1,
		AmountCents: 15000, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.SettleInstallment(tenantCtx, "exp335flush-settle", installment.ID, 15000,
		time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil); err != nil {
		t.Fatal(err)
	}

	// Teto total deliberadamente MAIOR que paymentExportWriteDeadline (15s),
	// ao contrário do teste do bloqueante 1: aqui o objetivo é isolar a falha
	// do Flush do BOM/cabeçalho (lote pequeno, que fica retido no buffer
	// interno do http.Server até um Flush explícito) da verificação de
	// contexto entre lotes — com um teto curto, l.ctx.Err() detectaria o
	// cancelamento ANTES do Flush bloqueado estourar, e qualquer stage=flush
	// observado seria por causa do ctx, não da propagação do erro do Flush
	// (achado P2 do parecer r2: "o teste entregue para no começo da resposta
	// e pode passar por uma escrita posterior que observa o contexto
	// cancelado").
	restore := finance.SetPaymentExportMaxDurationForTest(20 * time.Second)
	defer restore()

	// net.Pipe (não TCP real) de propósito: um socket TCP real teria o lote do
	// CSV amortecido pelo buffer de recepção do kernel mesmo sem nenhuma
	// leitura da aplicação, mascarando o travamento que este teste precisa
	// provocar. net.Pipe não tem buffer: Write só retorna quando alguém lê os
	// mesmos bytes do outro lado.
	//
	// logs é lido pela goroutine de teste enquanto o handler (em sua própria
	// goroutine, via httpSrv.Serve) ainda pode estar escrevendo o log de
	// abort — syncBuffer serializa os dois lados com mutex (parecer r2, #335,
	// achado 3: -race apontou essa corrida em bytes.Buffer.Write/String).
	logs := &syncBuffer{}
	logger := slog.New(slog.NewJSONHandler(logs, nil))
	owner := cashTestPrincipal(tenantID, uuid.New(), "owner")
	handler := httpserver.New(logger, httpserver.Options{
		Authenticator:       cashTestGate{"Bearer owner": owner},
		AuthenticatedRoutes: scopedAuthenticatedRoutes(repo),
	}).Handler()

	serverConn, client := net.Pipe()
	ln := newSingleConnListener(serverConn)
	httpSrv := &http.Server{Handler: handler}
	go func() { _ = httpSrv.Serve(ln) }()
	defer func() { _ = httpSrv.Close(); _ = ln.Close(); _ = client.Close() }()

	go func() {
		req, err := http.NewRequest(http.MethodGet, "http://pipe/v1/finance/payments/export.csv", nil)
		if err != nil {
			return
		}
		req.Header.Set("Authorization", "Bearer owner")
		_ = req.Write(client)
	}()

	// Lê só o suficiente para confirmar que a resposta começou (200 +
	// cabeçalhos) e então para de ler de vez: sem consumo, a escrita do
	// primeiro lote do CSV fica bloqueada no socket até o teto total vencer.
	resp, err := http.ReadResponse(bufio.NewReader(client), nil)
	if err != nil {
		t.Fatalf("ler cabeçalhos da resposta: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, esperado 200", resp.StatusCode)
	}

	// A segunda escrita (linha do pagamento) fica retida no Flush explícito
	// até o prazo por lote (paymentExportWriteDeadline, 15s) vencer — tempo
	// real de espera aqui, não um atalho de contexto curto (ver comentário do
	// teto acima).
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(logs.String(), `"http_export_aborted"`) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	logged := logs.String()
	if !strings.Contains(logged, `"http_export_aborted"`) {
		t.Fatalf("log de interrupção ausente (esperava stage=flush em até 5s): %s", logged)
	}
	if !strings.Contains(logged, `"stage":"flush"`) {
		t.Fatalf("etapa deveria ser flush (não audit), log: %s", logged)
	}
	if strings.Contains(logged, "audit") && strings.Contains(logged, `"stage":"audit"`) {
		t.Fatalf("classificação errada como audit: %s", logged)
	}
	if strings.Contains(logged, "15000") || strings.Contains(logged, "exp335flush-settle") {
		t.Fatalf("dado sensível do export vazou para o log: %s", logged)
	}
}

// syncBuffer serializa escrita e leitura de um bytes.Buffer com mutex: o
// slog.JSONHandler do servidor escreve nele em sua própria goroutine
// (httpSrv.Serve) enquanto a goroutine de teste faz polling com logs.String()
// — sem exclusão mútua, -race aponta corrida real entre os dois lados
// (parecer r2, #335, P2, achado 3).
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
