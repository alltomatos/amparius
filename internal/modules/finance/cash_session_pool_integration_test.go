package finance_test

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// dsnObrigatorio devolve o DSN do papel de aplicação e pula o teste sem ele.
func dsnObrigatorio(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN não definido")
	}
	return dsn
}

// TestCashSessionNaoPrendeSegundaConexaoPostgres prova a causa raiz medida no
// cartão H3NKEMrq: os endpoints de caixa resolviam o nome do operador dentro
// da transação do Financeiro, e o serviço do Identity abria a própria
// transação. Cada requisição prendia uma conexão e pedia outra; com
// concorrência igual ao tamanho do pool, todas esperavam para sempre.
//
// A prova é funcional e determinística: com pool de UMA conexão, a listagem, o
// detalhe e a busca por id têm de responder. Antes da correção, a resolução do
// nome bloqueava nessa única conexão e estourava o prazo.
func TestCashSessionNaoPrendeSegundaConexaoPostgres(t *testing.T) {
	dsn := dsnObrigatorio(t)
	f := setupCashA2(t)
	tenantID, companyID := f.tenant.TenantID, f.tenant.CompanyID
	ctx := cashCtx(tenantID, companyID, platformauth.FinanceCompanyScope{Global: true})

	// Nomes distintos para provar que a resolução em lote traz o nome certo de
	// cada linha, não só o do primeiro.
	for i := 0; i < 6; i++ {
		userID, sessionID := uuid.New(), uuid.New()
		if _, err := f.pool.Exec(f.ctx, `INSERT INTO identity.app_user (id,tenant_id,email,name,status)
			VALUES ($1,$2,$3,$4,'active')`, userID, tenantID,
			"pool-"+userID.String()+"@teste.local", "Operador "+userID.String()[:8]); err != nil {
			t.Fatalf("usuário %d: %v", i, err)
		}
		if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.cash_session
			(id,tenant_id,user_id,opening_amount,status,point_id,opened_at,closed_at,
			 expected_amount,counted_amount,difference_amount)
			VALUES ($1,$2,$3,50.00,'closed',$4, now() - make_interval(mins => $5),
			 now() - make_interval(mins => $5) + interval '1 hour', 50.00, 50.00, 0.00)`,
			sessionID, tenantID, userID, f.pointA, 900+i); err != nil {
			t.Fatalf("sessão %d: %v", i, err)
		}
	}

	// Pool de uma conexão, o pior caso possível para o padrão antigo.
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	cfg.MinConns = 0
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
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

	comPrazo := func(limit time.Duration) (context.Context, context.CancelFunc) {
		return context.WithTimeout(ctx, limit)
	}

	t.Run("lista com pool de uma conexão", func(t *testing.T) {
		callCtx, cancel := comPrazo(10 * time.Second)
		defer cancel()
		items, _, err := repo.ListCashSessionPage(callCtx, finance.CashSessionFilter{})
		if err != nil {
			t.Fatalf("lista bloqueou ou falhou com pool de 1 conexão: %v", err)
		}
		if len(items) < 13 {
			t.Fatalf("lista devolveu %d sessões, quer ao menos 13", len(items))
		}
		nomes, comUsuario := 0, 0
		for _, item := range items {
			if item.UserID == uuid.Nil {
				continue // sessão do balde legado, sem usuário de abertura
			}
			comUsuario++
			if item.OpenedByName != "" {
				nomes++
			}
		}
		if nomes != comUsuario {
			t.Fatalf("%d de %d sessões com usuário vieram com nome do operador", nomes, comUsuario)
		}
		if comUsuario < 12 {
			t.Fatalf("apenas %d sessões com usuário na lista, quer ao menos 12", comUsuario)
		}
	})

	t.Run("detalhe com pool de uma conexão", func(t *testing.T) {
		callCtx, cancel := comPrazo(10 * time.Second)
		defer cancel()
		detail, err := repo.GetCashReconciliation(callCtx, f.sessionAOpen)
		if err != nil {
			t.Fatalf("detalhe bloqueou ou falhou com pool de 1 conexão: %v", err)
		}
		if detail.Session.OpenedByName == "" {
			t.Fatalf("detalhe sem nome do operador")
		}
		if detail.CrossCompanyHistoricalCount != 1 {
			t.Fatalf("contagem cross-company = %d, quer 1", detail.CrossCompanyHistoricalCount)
		}
	})

	t.Run("busca por id com pool de uma conexão", func(t *testing.T) {
		callCtx, cancel := comPrazo(10 * time.Second)
		defer cancel()
		item, err := repo.GetCashSessionByID(callCtx, f.sessionAOpen)
		if err != nil {
			t.Fatalf("busca por id bloqueou ou falhou com pool de 1 conexão: %v", err)
		}
		if item.OpenedByName == "" {
			t.Fatalf("busca por id sem nome do operador")
		}
	})

	t.Run("concorrência igual ao pool não trava", func(t *testing.T) {
		cfg, err := pgxpool.ParseConfig(dsn)
		if err != nil {
			t.Fatal(err)
		}
		cfg.MaxConns = 2
		cfg.MinConns = 0
		concPool, err := pgxpool.NewWithConfig(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer concPool.Close()
		concDB, err := db.NewFromPool(concPool)
		if err != nil {
			t.Fatal(err)
		}
		concIdentities, err := identity.NewRepository(concDB)
		if err != nil {
			t.Fatal(err)
		}
		concRepo, err := finance.NewRepository(concDB, finance.WithAppUserNameResolver(concIdentities))
		if err != nil {
			t.Fatal(err)
		}

		var wg sync.WaitGroup
		errs := make(chan error, 4)
		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				callCtx, cancel := comPrazo(10 * time.Second)
				defer cancel()
				if i%2 == 0 {
					_, _, err := concRepo.ListCashSessionPage(callCtx, finance.CashSessionFilter{})
					if err != nil {
						errs <- err
					}
					return
				}
				if _, err := concRepo.GetCashReconciliation(callCtx, f.sessionAOpen); err != nil {
					errs <- err
				}
			}(i)
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Fatalf("requisição concorrente falhou com pool de 2 conexões: %v", err)
		}
	})
}

// TestCashSessionNomeEmLotePostgres prova que a listagem resolve os nomes em
// UMA consulta ao Identity, e não uma por sessão (N+1), ainda preenchendo o
// nome correto de cada linha.
func TestCashSessionNomeEmLotePostgres(t *testing.T) {
	dsn := dsnObrigatorio(t)
	f := setupCashA2(t)
	tenantID, companyID := f.tenant.TenantID, f.tenant.CompanyID
	ctx := cashCtx(tenantID, companyID, platformauth.FinanceCompanyScope{Global: true})

	// Trinta sessões fechadas com dez usuários distintos.
	userIDs := make([]uuid.UUID, 0, 10)
	for i := 0; i < 10; i++ {
		var id uuid.UUID
		if err := f.pool.QueryRow(f.ctx, `INSERT INTO identity.app_user (tenant_id,email,name,status)
			VALUES ($1,$2,$3,'active') RETURNING id`,
			tenantID, "lote-"+uuid.NewString()+"@teste.local", "Lote "+uuid.NewString()[:8]).Scan(&id); err != nil {
			t.Fatalf("usuário %d: %v", i, err)
		}
		userIDs = append(userIDs, id)
	}
	for i := 0; i < 30; i++ {
		if _, err := f.pool.Exec(f.ctx, `INSERT INTO finance.cash_session
			(id,tenant_id,user_id,opening_amount,status,point_id,opened_at,closed_at,
			 expected_amount,counted_amount,difference_amount)
			VALUES ($1,$2,$3,10.00,'closed',$4, now() - make_interval(mins => $5),
			 now() - make_interval(mins => $5) + interval '30 minutes', 10.00, 10.00, 0.00)`,
			uuid.New(), tenantID, userIDs[i%len(userIDs)], f.pointA, 700+i); err != nil {
			t.Fatalf("sessão %d: %v", i, err)
		}
	}

	counter := &queryCounter{}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 2
	cfg.MinConns = 0
	cfg.ConnConfig.Tracer = counter
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	database, err := db.NewFromPool(pool)
	if err != nil {
		t.Fatal(err)
	}
	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := finance.NewRepository(database, finance.WithAppUserNameResolver(identities))
	if err != nil {
		t.Fatal(err)
	}

	counter.reset()
	items, _, err := repo.ListCashSessionPage(ctx, finance.CashSessionFilter{})
	if err != nil {
		t.Fatalf("lista: %v", err)
	}
	identityQueries := counter.count("FROM identity.app_user")
	if identityQueries != 1 {
		t.Fatalf("listagem consultou identity.app_user %d vezes, quer 1 (N+1)", identityQueries)
	}
	if total := counter.total(); total > 15 {
		t.Fatalf("listagem emitiu %d consultas para %d itens, quer no máximo 15", total, len(items))
	}
	// Cada linha com o nome do seu próprio operador, não o de outra linha.
	nomes := map[string]bool{}
	comUsuario := 0
	for _, item := range items {
		if item.UserID == uuid.Nil {
			continue
		}
		comUsuario++
		if item.OpenedByName == "" {
			t.Fatalf("sessão %s sem nome do operador", item.ID)
		}
		nomes[item.OpenedByName] = true
	}
	if len(nomes) < 5 {
		t.Fatalf("nomes distintos = %d, quer ao menos 5 (nomes trocados?)", len(nomes))
	}
	if comUsuario < 25 {
		t.Fatalf("apenas %d sessões com usuário na lista, quer ao menos 25", comUsuario)
	}
}
