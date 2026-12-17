package finance

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/alltomatos/amparius/internal/platform/audit"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const MaxFinanceAmountCents int64 = 999999999999999
const bankAccountCreatedAction = "finance.bank_account.created"
const bankAccountMutationCounter = "amparius_finance_bank_account_mutations_total"

var errBankAccountDuplicate = errors.New("identificador bancário duplicado")

// ErrFinanceAmountLimitExceeded indica dado financeiro armazenado ou agregado
// acima do limite seguro do contrato (MAX_FINANCE_AMOUNT_CENTS). Falha
// fechada sem corpo parcial; reutilizado pela projeção e pela listagem.
var ErrFinanceAmountLimitExceeded = errors.New("valor excede o limite monetário suportado")

// Erros de escrita nova de baixa com conta bancária (contrato #274 §5.3).
var ErrBankAccountInactive = errors.New("conta bancária inativa; escolha uma conta ativa ou baixe sem conta")
var ErrBankAccountCompanyRequired = errors.New("título sem empresa vinculada não aceita conta bancária")

type BankAccount struct {
	ID                  uuid.UUID `json:"id"`
	CompanyID           uuid.UUID `json:"company_id"`
	Name                string    `json:"name"`
	Kind                string    `json:"kind"`
	BankCode            *string   `json:"bank_code"`
	Branch              *string   `json:"branch"`
	AccountNumber       *string   `json:"account_number"`
	Status              string    `json:"status"`
	OpeningBalanceCents int64     `json:"opening_balance_cents"`
	OpeningBalanceAt    *string   `json:"opening_balance_at"`
	Version             int       `json:"version"`
	IdempotencyKey      *string   `json:"idempotency_key,omitempty"`
}

type bankAccountPayload struct {
	CompanyID           uuid.UUID       `json:"company_id"`
	Name                string          `json:"name"`
	Kind                string          `json:"kind"`
	BankCode            *string         `json:"bank_code"`
	Branch              *string         `json:"branch"`
	AccountNumber       *string         `json:"account_number"`
	OpeningBalanceCents json.RawMessage `json:"opening_balance_cents"`
	OpeningBalanceAt    *string         `json:"opening_balance_at"`
}

func bankAccountText(raw *string, limit int) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	// btrim(text) sem segundo argumento remove apenas espaços ASCII.
	cleaned := strings.Trim(*raw, " ")
	if cleaned == "" {
		return nil, nil
	}
	if strings.ContainsRune(cleaned, 0) || utf8.RuneCountInString(cleaned) > limit {
		return nil, ErrInvalidHTTPFinanceRequest
	}
	return &cleaned, nil
}

func (p bankAccountPayload) account() (BankAccount, error) {
	name := strings.TrimSpace(p.Name)
	if p.CompanyID == uuid.Nil || name == "" || strings.ContainsRune(name, 0) || utf8.RuneCountInString(name) > 120 || (p.Kind != "checking" && p.Kind != "savings") {
		return BankAccount{}, ErrInvalidHTTPFinanceRequest
	}
	bank, err := bankAccountText(p.BankCode, 10)
	if err != nil {
		return BankAccount{}, err
	}
	branch, err := bankAccountText(p.Branch, 20)
	if err != nil {
		return BankAccount{}, err
	}
	number, err := bankAccountText(p.AccountNumber, 30)
	if err != nil {
		return BankAccount{}, err
	}
	balance, err := financeAmount(p.OpeningBalanceCents, false)
	if err != nil || balance > MaxFinanceAmountCents {
		return BankAccount{}, ErrInvalidHTTPFinanceRequest
	}
	date, err := financeDate("opening_balance_at", p.OpeningBalanceAt, true)
	if err != nil || date.Year() < 1 {
		return BankAccount{}, ErrInvalidHTTPFinanceRequest
	}
	openingAt := date.Format(time.DateOnly)
	return BankAccount{CompanyID: p.CompanyID, Name: name, Kind: p.Kind, BankCode: bank, Branch: branch, AccountNumber: number, OpeningBalanceCents: balance, OpeningBalanceAt: &openingAt}, nil
}

const bankAccountColumns = `id,company_id,name,kind,NULLIF(btrim(bank_code),''),NULLIF(btrim(branch),''),
 NULLIF(btrim(account_number),''),status,(opening_balance*100)::bigint,to_char(opening_balance_at,'YYYY-MM-DD'),version,idempotency_key`

func (item *BankAccount) scan(row pgx.Row) error {
	return row.Scan(&item.ID, &item.CompanyID, &item.Name, &item.Kind, &item.BankCode, &item.Branch, &item.AccountNumber,
		&item.Status, &item.OpeningBalanceCents, &item.OpeningBalanceAt, &item.Version, &item.IdempotencyKey)
}

// authorizeFinanceCompanyTarget aplica a fronteira comum de leitura/escrita
// por empresa-alvo (#274): visibilidade no escopo (404 opaco), existência no
// tenant (404) e permissão financeira efetiva na empresa-alvo (403).
func (r *Repository) authorizeFinanceCompanyTarget(ctx context.Context, company uuid.UUID, action string) (uuid.UUID, error) {
	if err := requireFinanceVisibility(ctx, company); err != nil {
		return uuid.Nil, err
	}
	tenant, err := db.TenantFromContext(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if r.costCenterAccess == nil {
		return uuid.Nil, errors.New("resolução de empresa indisponível")
	}
	exists, err := r.costCenterAccess.CompanyBelongsToTenant(ctx, tenant, company)
	if err != nil {
		return uuid.Nil, err
	}
	if !exists {
		return uuid.Nil, ErrNotFound
	}
	allowed, err := r.hasEffectiveFinanceCompanyPermission(ctx, tenant, company, action)
	if err != nil {
		return uuid.Nil, err
	}
	if !allowed {
		return uuid.Nil, ErrFinanceScopeDenied
	}
	return tenant, nil
}

func (r *Repository) CreateBankAccount(ctx context.Context, key string, input BankAccount) (BankAccount, bool, error) {
	tenant, err := r.authorizeFinanceCompanyTarget(ctx, input.CompanyID, "write")
	if err != nil {
		return BankAccount{}, false, err
	}
	active, err := db.CompanyFromContext(ctx)
	if err != nil || active != input.CompanyID {
		return BankAccount{}, false, financeCompanyMismatch{companyID: input.CompanyID, message: "troque para a empresa ativa da sessão"}
	}
	var item BankAccount
	created := false
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockFinanceKey(ctx, tx, tenant, "bank-account-create", key); err != nil {
			return err
		}
		// Só expõe a conta após confirmar que o replay pertence ao mesmo CNPJ.
		var existingCompany uuid.UUID
		err := tx.QueryRow(ctx, `SELECT company_id FROM finance.bank_account WHERE tenant_id=$1 AND idempotency_key=$2`, tenant, key).Scan(&existingCompany)
		if err == nil {
			if existingCompany != input.CompanyID {
				return ErrIdempotencyConflict
			}
			if err := item.scan(tx.QueryRow(ctx, `SELECT `+bankAccountColumns+` FROM finance.bank_account WHERE tenant_id=$1 AND company_id=$2 AND idempotency_key=$3`, tenant, input.CompanyID, key)); err != nil {
				return err
			}
			if !sameBankAccountInput(item, input) {
				return ErrIdempotencyConflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		complete := input.BankCode != nil && input.Branch != nil && input.AccountNumber != nil
		if complete {
			tuple, err := json.Marshal([]string{input.CompanyID.String(), *input.BankCode, *input.Branch, *input.AccountNumber})
			if err != nil {
				return err
			}
			if err := lockFinanceKey(ctx, tx, tenant, "bank-account-identifier", string(tuple)); err != nil {
				return err
			}
			var duplicate bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM finance.bank_account
    WHERE tenant_id=$1 AND company_id=$2 AND NULLIF(btrim(bank_code),'')=$3
    AND NULLIF(btrim(branch),'')=$4 AND NULLIF(btrim(account_number),'')=$5)`, tenant, input.CompanyID, input.BankCode, input.Branch, input.AccountNumber).Scan(&duplicate); err != nil {
				return err
			}
			if duplicate {
				return errBankAccountDuplicate
			}
		}
		openingBalance, err := centsToNumeric(input.OpeningBalanceCents)
		if err != nil {
			return err
		}
		err = item.scan(tx.QueryRow(ctx, `INSERT INTO finance.bank_account
   (tenant_id,company_id,name,kind,bank_code,branch,account_number,status,opening_balance,opening_balance_at,idempotency_key)
   VALUES($1,$2,$3,$4,$5,$6,$7,'active',$8::numeric,$9::text::date,$10) RETURNING `+bankAccountColumns,
			tenant, input.CompanyID, input.Name, input.Kind, input.BankCode, input.Branch, input.AccountNumber, openingBalance, input.OpeningBalanceAt, key))
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "bank_account_creation_identifier_uq" {
				return errBankAccountDuplicate
			}
			return err
		}
		detail, err := bankAccountAuditDetail(tenant, item, complete)
		if err != nil {
			return err
		}
		if _, err := audit.AppendTx(ctx, tx, audit.Entry{Action: bankAccountCreatedAction, ResourceType: "finance.bank_account", ResourceID: item.ID,
			Outcome: audit.OutcomeSuccess, Detail: detail, RetentionUntil: time.Now().UTC().Add(financeAuditRetention)}); err != nil {
			return err
		}
		created = true
		return nil
	})
	if err != nil {
		return BankAccount{}, false, err
	}
	if created && r.metrics != nil {
		r.metrics.AddCounter(bankAccountMutationCounter, map[string]string{"action": "created"}, 1)
	}
	if created && r.logger != nil {
		r.logger.InfoContext(ctx, "finance_bank_account_created", "tenant_id", tenant, "company_id", item.CompanyID, "bank_account_id", item.ID, "outcome", "success")
	}
	return item, created, nil
}

// bankAccountAuditDetail monta o payload explícito aceito por
// audit.ValidateDetail: somente IDs, códigos controlados, valor e data; nunca
// name, bank_code, branch ou account_number.
func bankAccountAuditDetail(tenant uuid.UUID, item BankAccount, complete bool) (json.RawMessage, error) {
	return json.Marshal(map[string]any{
		"tenant_id":                tenant,
		"bank_account_id":          item.ID,
		"company_id":               item.CompanyID,
		"kind":                     item.Kind,
		"status":                   item.Status,
		"opening_balance_cents":    item.OpeningBalanceCents,
		"opening_balance_at":       item.OpeningBalanceAt,
		"bank_identifier_complete": complete,
	})
}

func sameBankAccountInput(stored, input BankAccount) bool {
	same := func(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
	return stored.CompanyID == input.CompanyID && stored.Name == input.Name && stored.Kind == input.Kind &&
		same(stored.BankCode, input.BankCode) && same(stored.Branch, input.Branch) && same(stored.AccountNumber, input.AccountNumber) &&
		stored.OpeningBalanceCents == input.OpeningBalanceCents && same(stored.OpeningBalanceAt, input.OpeningBalanceAt)
}

func (r *Repository) ListBankAccounts(ctx context.Context, company uuid.UUID, status string, limit, offset int) ([]BankAccount, error) {
	if company == uuid.Nil || (status != "" && status != "active" && status != "inactive") || limit < 1 || limit > 101 || offset < 0 {
		return nil, ErrInvalidHTTPFinanceRequest
	}
	tenant, err := r.authorizeFinanceCompanyTarget(ctx, company, "read")
	if err != nil {
		return nil, err
	}
	items := []BankAccount{}
	err = r.database.WithTenantReadTx(db.WithCompany(ctx, company), func(ctx context.Context, tx pgx.Tx) error {
		var above bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM finance.bank_account WHERE tenant_id=$1 AND company_id=$2 AND opening_balance*100>$3::bigint)`, tenant, company, MaxFinanceAmountCents).Scan(&above); err != nil {
			return err
		}
		if above {
			return ErrFinanceAmountLimitExceeded
		}
		rows, err := tx.Query(ctx, `SELECT `+bankAccountColumns+` FROM finance.bank_account
   WHERE tenant_id=$1 AND company_id=$2 AND ($3='' OR status=$3) ORDER BY name,id LIMIT $4 OFFSET $5`, tenant, company, status, limit, offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item BankAccount
			if err := item.scan(rows); err != nil {
				return err
			}
			if item.OpeningBalanceCents > MaxFinanceAmountCents {
				return ErrFinanceAmountLimitExceeded
			}
			item.IdempotencyKey = nil
			items = append(items, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}

func (h productionHandler) createBankAccount(w http.ResponseWriter, r *http.Request) {
	key, err := idempotencyKey(r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	payload, err := decodeFinanceBody[bankAccountPayload](w, r)
	if err != nil {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	input, err := payload.account()
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	item, created, err := h.service.CreateBankAccount(r.Context(), key, input)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeFinanceProductionJSON(w, status, item)
}

func (h productionHandler) listBankAccounts(w http.ResponseWriter, r *http.Request) {
	company, err := uuid.Parse(r.URL.Query().Get("company_id"))
	limit, offset, pageErr := categoryPage(r)
	if err != nil || company == uuid.Nil || pageErr != nil {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	items, err := h.service.ListBankAccounts(r.Context(), company, r.URL.Query().Get("status"), limit+1, offset)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	var next *int
	if len(items) > limit {
		value := offset + limit
		next = &value
		items = items[:limit]
	}
	writeFinanceProductionJSON(w, http.StatusOK, map[string]any{"items": items, "next_offset": next})
}

// requireActiveBankAccountForNewWrite aplica as guardas novas de conta em
// escrita nova (§5.3/§5.4): depois da visibilidade/coerência feita por
// requirePaymentReferencesScope, exige conta ativa (409 BANK_ACCOUNT_INACTIVE)
// e título com empresa (409 BANK_ACCOUNT_COMPANY_REQUIRED). Replay idempotente
// não passa por aqui.
func requireActiveBankAccountForNewWrite(ctx context.Context, tx pgx.Tx, tenantID, bankAccountID uuid.UUID, titleCompany *uuid.UUID) error {
	if bankAccountID == uuid.Nil {
		return nil
	}
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM finance.bank_account WHERE tenant_id=$1 AND id=$2`, tenantID, bankAccountID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if status != "active" {
		return ErrBankAccountInactive
	}
	if titleCompany == nil {
		return ErrBankAccountCompanyRequired
	}
	return nil
}

// As permissões do alvo são conferidas na mesma fonte usada pelos centros de custo.
func (r *Repository) hasEffectiveFinanceCompanyPermission(ctx context.Context, tenant, company uuid.UUID, action string) (bool, error) {
	principal, err := auth.PrincipalFromContext(ctx)
	if err != nil || principal.TenantID != tenant || r.costCenterAccess == nil {
		return false, nil
	}
	grants, err := r.costCenterAccess.ListEffectivePermissions(ctx, tenant, principal.UserID, company)
	if err != nil {
		return false, err
	}
	for _, grant := range grants {
		if grant.ModuleCode == "finance" && grant.Action == action && grant.RecordScope == auth.RecordScopeAll {
			return true, nil
		}
	}
	return false, nil
}
