package finance_test

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestCashSessionLatencyMeasure mede a latência de GET /v1/finance/cash-sessions
// e /{id} contra Postgres real, com volume realista e pool pequeno (o formato de
// host único de hml). Não roda na suíte normal: exige AMPA_MEASURE_CASH=1,
// porque semeia milhares de linhas e faz dezenas de requisições.
//
// O medidor é evidência; ele não altera o produto. Uso:
//
//	$env:AMPA_MEASURE_CASH="1"
//	$env:AMPA_TEST_POSTGRES_DSN="postgres://amparius_app:amparius@localhost:55433/amparius"
//	$env:AMPA_TEST_POSTGRES_ADMIN_DSN="postgres://amparius:amparius@localhost:55433/amparius"
//	go test ./internal/modules/finance -run TestCashSessionLatencyMeasure -v -count=1
func TestCashSessionLatencyMeasure(t *testing.T) {
	if os.Getenv("AMPA_MEASURE_CASH") == "" {
		t.Skip("AMPA_MEASURE_CASH não definido; medidor de latência fora da suíte normal")
	}
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if dsn == "" || adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN e AMPA_TEST_POSTGRES_ADMIN_DSN são necessários")
	}
	f := setupCashA2(t)
	tenantID, companyID := f.tenant.TenantID, f.tenant.CompanyID
	ctx := cashCtx(tenantID, companyID, platformauth.FinanceCompanyScope{Global: true})

	const (
		movements     = 3000
		ownPayments   = 1500
		otherPayments = 1500
		otherSessions = 220
		users         = 20
		iterations    = 25
	)

	// Usuários para exercitar a resolução de nome por linha.
	userIDs := make([]uuid.UUID, 0, users)
	for i := 0; i < users; i++ {
		var id uuid.UUID
		if err := f.pool.QueryRow(f.ctx, `INSERT INTO identity.app_user (tenant_id,email,name,status)
			VALUES ($1,$2,$3,'active') RETURNING id`,
			tenantID, fmt.Sprintf("latency-%d-%s@teste.local", i, uuid.NewString()), fmt.Sprintf("Operador %d", i)).Scan(&id); err != nil {
			t.Fatalf("usuário %d: %v", i, err)
		}
		userIDs = append(userIDs, id)
	}

	// Sessões extras: a lista devolve a página cheia (100 linhas) e cada linha
	// resolve um nome, que é o caminho N+1 investigado. São fechadas porque o
	// índice único garante uma sessão aberta por usuário.
	for i := 0; i < otherSessions; i++ {
		if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.cash_session
			(id,tenant_id,user_id,opening_amount,status,point_id,opened_at,closed_at,
			 expected_amount,counted_amount,difference_amount)
			VALUES ($1,$2,$3,100.00,'closed',$4, now() - make_interval(mins => $5),
			 now() - make_interval(mins => $5) + interval '2 hours',
			 100.00, 100.00, 0.00)`,
			uuid.New(), tenantID, userIDs[i%len(userIDs)], f.pointA, 5000+i); err != nil {
			t.Fatalf("sessão extra %d: %v", i, err)
		}
	}

	// Movimentos na sessão de detalhe.
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.cash_movement (tenant_id,session_id,kind,amount,reason,occurred_at)
		SELECT $1, $2, CASE WHEN g % 3 = 0 THEN 'out' ELSE 'in' END, (g % 500) + 1,
			'movimento de carga', now() - make_interval(secs => g)
		FROM generate_series(1,$3) AS g`, tenantID, f.sessionAOpen, movements); err != nil {
		t.Fatalf("movimentos: %v", err)
	}

	// Títulos/parcelas/pagamentos: metade na empresa da sessão, metade na
	// empresa B do mesmo tenant, para exercitar a contagem cross-company.
	seedPayments := func(prefix string, company uuid.UUID, count int) {
		t.Helper()
		if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.title (id,tenant_id,direction,amount,due_date,status,origin,company_id,description)
			SELECT gen_random_uuid(), $1, 'payable', 100.00, current_date, 'open', 'manual', $2, 'latency-seed'
			FROM generate_series(1,$3)`, tenantID, company, count); err != nil {
			t.Fatalf("títulos %s: %v", prefix, err)
		}
		if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.installment (id,tenant_id,title_id,number,amount,due_date,status)
			SELECT gen_random_uuid(), t.tenant_id, t.id, 1, 100.00, current_date, 'open'
			FROM finance.title t WHERE t.tenant_id=$1 AND t.company_id=$2 AND t.description='latency-seed'`, tenantID, company); err != nil {
			t.Fatalf("parcelas %s: %v", prefix, err)
		}
		if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.payment
			(tenant_id,installment_id,amount,principal_amount,paid_at,method,session_id)
			SELECT i.tenant_id, i.id, 100.00, 100.00, now(), 'pix', $1
			FROM finance.installment i JOIN finance.title t ON t.tenant_id=i.tenant_id AND t.id=i.title_id
			WHERE i.tenant_id=$2 AND t.company_id=$3 AND t.description='latency-seed'`, f.sessionAOpen, tenantID, company); err != nil {
			t.Fatalf("pagamentos %s: %v", prefix, err)
		}
	}
	seedPayments("própria", companyID, ownPayments)
	seedPayments("outra", f.companyB, otherPayments)

	// AMPA_ANALYZE=1 força ANALYZE depois da carga: separa custo de consulta
	// com estatística fresca do plano escolhido com estatística recém-inserida.
	if os.Getenv("AMPA_ANALYZE") != "" {
		for _, table := range []string{"finance.payment", "finance.installment", "finance.title",
			"finance.cash_movement", "finance.cash_session"} {
			if _, err := f.pool.Exec(f.ctx, "ANALYZE "+table); err != nil {
				t.Fatalf("analyze %s: %v", table, err)
			}
		}
		t.Logf("ANALYZE executado após a carga")
	}

	// Mede com o pool pequeno (host único de hml) e com um pool mais folgado,
	// para separar custo de consulta de contenção de conexão.
	type measurement struct {
		name   string
		pool   int32
		list   []time.Duration
		detail []time.Duration
		errors []string
		conc   []time.Duration
		concEr []string
		listQ  int
		nameQ  int
	}
	run := func(poolSize int32) measurement {
		m := measurement{name: fmt.Sprintf("pool=%d", poolSize), pool: poolSize}
		counter := &queryCounter{}
		cfg, err := pgxpool.ParseConfig(dsn)
		if err != nil {
			t.Fatal(err)
		}
		cfg.MaxConns = poolSize
		cfg.MinConns = 0
		cfg.ConnConfig.Tracer = counter
		pool, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		limited, err := db.NewFromPool(pool)
		if err != nil {
			t.Fatal(err)
		}
		identities, err := identity.NewRepository(limited)
		if err != nil {
			t.Fatal(err)
		}
		repo, err := finance.NewRepository(limited, finance.WithAppUserNameResolver(identities))
		if err != nil {
			t.Fatal(err)
		}

		// Aquecimento: uma chamada de cada rota.
		if _, _, err := repo.ListCashSessionPage(ctx, finance.CashSessionFilter{}); err != nil {
			t.Fatalf("aquecimento lista: %v", err)
		}
		if _, err := repo.GetCashReconciliation(ctx, f.sessionAOpen); err != nil {
			t.Fatalf("aquecimento detalhe: %v", err)
		}

		counter.reset()
		items, _, err := repo.ListCashSessionPage(ctx, finance.CashSessionFilter{})
		if err != nil {
			t.Fatalf("lista contada: %v", err)
		}
		m.listQ = counter.total()
		m.nameQ = counter.count("FROM identity.app_user")

		if os.Getenv("AMPA_EXPLAIN") != "" && poolSize == 4 {
			counter.reset()
			if _, err := repo.GetCashReconciliation(ctx, f.sessionAOpen); err != nil {
				t.Fatalf("detalhe para EXPLAIN: %v", err)
			}
			explainCaptured(t, limited, ctx, counter.snapshot(), "detalhe")
			counter.reset()
			if _, _, err := repo.ListCashSessionPage(ctx, finance.CashSessionFilter{}); err != nil {
				t.Fatalf("lista para EXPLAIN: %v", err)
			}
			explainCaptured(t, limited, ctx, counter.snapshot(), "lista")
			counter.reset()
		}

		timeIt := func(fn func() error) time.Duration {
			start := time.Now()
			err := fn()
			elapsed := time.Since(start)
			if err != nil {
				m.errors = append(m.errors, err.Error())
			}
			return elapsed
		}
		for i := 0; i < iterations; i++ {
			m.list = append(m.list, timeIt(func() error {
				_, _, err := repo.ListCashSessionPage(ctx, finance.CashSessionFilter{})
				return err
			}))
			duration := timeIt(func() error {
				_, err := repo.GetCashReconciliation(ctx, f.sessionAOpen)
				return err
			})
			if duration > 500*time.Millisecond {
				stat := pool.Stat()
				t.Logf("%s detalhe lento na iteração %d: %s (aquisições=%d vazias=%d novasConexões=%d totalConexões=%d ociosas=%d)",
					m.name, i, duration, stat.AcquireCount(), stat.EmptyAcquireCount(), stat.NewConnsCount(),
					stat.TotalConns(), stat.IdleConns())
			}
			m.detail = append(m.detail, duration)
		}

		// Concorrência: o navegador abre lista, detalhe, aprovações e fila ao
		// mesmo tempo. Com pool pequeno, requisições que seguram uma conexão e
		// pedem outra mostram o pico.
		var wg sync.WaitGroup
		var mu sync.Mutex
		for worker := 0; worker < int(poolSize); worker++ {
			wg.Add(1)
			go func(worker int) {
				defer wg.Done()
				for i := 0; i < 8; i++ {
					callCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
					start := time.Now()
					var err error
					if (worker+i)%2 == 0 {
						_, _, err = repo.ListCashSessionPage(callCtx, finance.CashSessionFilter{})
					} else {
						_, err = repo.GetCashReconciliation(callCtx, f.sessionAOpen)
					}
					elapsed := time.Since(start)
					cancel()
					mu.Lock()
					m.conc = append(m.conc, elapsed)
					if err != nil {
						m.concEr = append(m.concEr, fmt.Sprintf("worker %d: %v", worker, err))
					}
					mu.Unlock()
				}
			}(worker)
		}
		wg.Wait()
		t.Logf("%s: lista com %d itens; %d consultas na lista, %d em identity.app_user",
			m.name, len(items), m.listQ, m.nameQ)
		return m
	}

	report := func(m measurement) {
		t.Logf("%s lista    p50=%s p95=%s max=%s erros=%d",
			m.name, pct(m.list, 50), pct(m.list, 95), maxDur(m.list), len(m.errors))
		t.Logf("%s detalhe  p50=%s p95=%s max=%s erros=%d",
			m.name, pct(m.detail, 50), pct(m.detail, 95), maxDur(m.detail), len(m.errors))
		t.Logf("%s concorrência p50=%s p95=%s max=%s erros=%d",
			m.name, pct(m.conc, 50), pct(m.conc, 95), maxDur(m.conc), len(m.concEr))
		for _, item := range m.concEr {
			t.Logf("%s erro: %s", m.name, item)
		}
	}

	for _, size := range []int32{4, 16} {
		t.Logf("--- volume: %d movimentos, %d pagamentos (%d em outra empresa), %d sessões, %d usuários",
			movements, ownPayments+otherPayments, otherPayments, otherSessions, users)
		report(run(size))
	}
}

// queryCounter conta as consultas emitidas pelo pool medido e guarda SQL e
// argumentos para o EXPLAIN ANALYZE reproduzir exatamente o que o produto
// executou (sem copiar o texto das queries, que pode divergir do código).
type queryCounter struct {
	mu      sync.Mutex
	queries []string
	calls   []capturedQuery
}

type capturedQuery struct {
	sql  string
	args []any
}

func (c *queryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	c.mu.Lock()
	c.queries = append(c.queries, data.SQL)
	if len(data.Args) > 0 {
		c.calls = append(c.calls, capturedQuery{sql: data.SQL, args: data.Args})
	}
	c.mu.Unlock()
	return ctx
}

func (c *queryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (c *queryCounter) reset() {
	c.mu.Lock()
	c.queries = nil
	c.mu.Unlock()
}

func (c *queryCounter) total() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.queries)
}

func (c *queryCounter) count(needle string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	total := 0
	for _, query := range c.queries {
		if strings.Contains(query, needle) {
			total++
		}
	}
	return total
}

func (c *queryCounter) snapshot() []capturedQuery {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]capturedQuery(nil), c.calls...)
}

// explainCaptured roda EXPLAIN (ANALYZE, BUFFERS, FORMAT TEXT) sobre o SQL e os
// argumentos que o produto executou de verdade, dentro de uma transação com
// tenant/empresa do contexto. Só as consultas de finance.* entram.
func explainCaptured(t *testing.T, database *db.DB, ctx context.Context, calls []capturedQuery, label string) {
	t.Helper()
	seen := map[string]bool{}
	for _, call := range calls {
		if !strings.Contains(call.sql, "finance.") {
			continue
		}
		if seen[call.sql] {
			continue
		}
		seen[call.sql] = true
		var plan []string
		err := database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS, FORMAT TEXT) "+call.sql, call.args...)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var line string
				if err := rows.Scan(&line); err != nil {
					return err
				}
				plan = append(plan, line)
			}
			return rows.Err()
		})
		if err != nil {
			t.Logf("EXPLAIN %s falhou: %v", label, err)
			continue
		}
		t.Logf("EXPLAIN %s (%d linhas de plano):\n%s", label, len(plan), strings.Join(plan, "\n"))
	}
}

func pct(values []time.Duration, p int) time.Duration {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]time.Duration(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	index := (p*len(sorted) + 99) / 100
	if index < 1 {
		index = 1
	}
	if index > len(sorted) {
		index = len(sorted)
	}
	return sorted[index-1]
}

func maxDur(values []time.Duration) time.Duration {
	var max time.Duration
	for _, value := range values {
		if value > max {
			max = value
		}
	}
	return max
}
