package finance

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// defaultCashFlowHorizonDays é o horizonte padrão quando o CNPJ não tem linha
// em finance.cash_flow_setting (ADR 0058 §1.2/§7); nunca herdado de outro CNPJ.
const defaultCashFlowHorizonDays = 90

const cashFlowDateLayout = "2006-01-02"

// CashFlowEntry é um lançamento (título em aberto ou ciclo de assinatura
// pendente) projetado no horizonte. Direction é "in" (recebível/ciclo) ou
// "out" (pagável); AmountCents é sempre positivo, o sinal já está em
// Direction.
type CashFlowEntry struct {
	Date        time.Time
	Direction   string
	AmountCents int64
	Source      string
	ReferenceID uuid.UUID
}

type CashFlowDailyBalance struct {
	Date         time.Time
	BalanceCents int64
}

// BankOpeningBalanceExcluded lista uma conta ativa checking/savings com saldo
// inicial > 0 fora da soma por data futura ou ausente (§6.3).
type BankOpeningBalanceExcluded struct {
	BankAccountID       uuid.UUID
	Reason              string
	OpeningBalanceCents int64
	OpeningBalanceAt    *string
}

// CashFlowProjection é o fluxo de caixa projetado por CNPJ (ADR 0058 §7).
// Calculado sob demanda, nunca persistido (AC-20): repetir a consulta com os
// mesmos dados devolve o mesmo resultado.
type CashFlowProjection struct {
	CompanyID                  uuid.UUID
	HorizonDays                int
	StartDate                  time.Time
	OpeningBalanceCents        int64
	BankBalanceAvailable       bool
	Entries                    []CashFlowEntry
	DailyBalance               []CashFlowDailyBalance
	ClosingBalanceCents        int64
	BankOpeningBalanceExcluded []BankOpeningBalanceExcluded
}

// checkedAddCents soma centavos verificando overflow de int64 e o limite
// monetário seguro do contrato (§3.3): qualquer intermediário ou saída fora de
// [-MAX_FINANCE_AMOUNT_CENTS, +MAX_FINANCE_AMOUNT_CENTS] falha fechado.
func checkedAddCents(a, b int64) (int64, error) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, ErrFinanceAmountLimitExceeded
	}
	sum := a + b
	if sum < -MaxFinanceAmountCents || sum > MaxFinanceAmountCents {
		return 0, ErrFinanceAmountLimitExceeded
	}
	return sum, nil
}

// ProjectCashFlow calcula a projeção de caixa de um CNPJ pelo horizonte
// configurado (ou pelo override explícito). Composição (ADR 0058 §7, #274):
// saldo inicial (contas bancárias ativas checking/savings com data elegível +
// sessões de caixa abertas) + títulos em aberto + ciclos pending de plan_cycle.
// Acesso pela mesma fronteira da listagem de contas (#274 §6.1) e aritmética
// verificada em toda a cadeia; falha fechada com 409
// FINANCE_AMOUNT_LIMIT_EXCEEDED sem corpo parcial. Somente leitura.
func (r *Repository) ProjectCashFlow(ctx context.Context, companyID uuid.UUID, horizonOverride *int) (CashFlowProjection, error) {
	if companyID == uuid.Nil {
		return CashFlowProjection{}, fmt.Errorf("%w: company_id é obrigatório", ErrInvalidHTTPFinanceRequest)
	}
	tenantID, err := r.authorizeFinanceCompanyTarget(ctx, companyID, "read")
	if err != nil {
		return CashFlowProjection{}, err
	}
	if horizonOverride != nil && (*horizonOverride < 1 || *horizonOverride > 365) {
		return CashFlowProjection{}, fmt.Errorf("%w: horizon_days deve estar entre 1 e 365", ErrInvalidHTTPFinanceRequest)
	}

	result := CashFlowProjection{CompanyID: companyID, BankBalanceAvailable: true}
	startDate := cashFlowStartDate(time.Now())
	result.StartDate = startDate

	err = r.database.WithTenantReadTx(db.WithCompany(ctx, companyID), func(ctx context.Context, tx pgx.Tx) error {
		var aboveLimit bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM finance.bank_account
			WHERE tenant_id=$1 AND company_id=$2 AND opening_balance * 100 > $3::bigint)`,
			tenantID, companyID, MaxFinanceAmountCents).Scan(&aboveLimit); err != nil {
			return fmt.Errorf("checar limite monetário da projeção: %w", err)
		}
		if aboveLimit {
			return ErrFinanceAmountLimitExceeded
		}

		horizonDays := defaultCashFlowHorizonDays
		if horizonOverride != nil {
			horizonDays = *horizonOverride
		} else {
			var configured int
			lookupErr := tx.QueryRow(ctx,
				`SELECT horizon_days FROM finance.cash_flow_setting WHERE tenant_id=$1 AND company_id=$2`,
				tenantID, companyID).Scan(&configured)
			switch {
			case lookupErr == nil:
				horizonDays = configured
			case errors.Is(lookupErr, pgx.ErrNoRows):
				horizonDays = defaultCashFlowHorizonDays
			default:
				return lookupErr
			}
		}
		result.HorizonDays = horizonDays
		endDate := startDate.AddDate(0, 0, horizonDays-1)
		startText := startDate.Format(cashFlowDateLayout)

		// Saldo inicial bancário manual (§6.2): só contas ativas
		// checking/savings; data futura/ausente fica fora e vai para o aviso;
		// kind='cash' legado e inativas não somam nem aparecem no aviso.
		bankRows, err := tx.Query(ctx, `SELECT id, opening_balance::text, to_char(opening_balance_at,'YYYY-MM-DD')
			FROM finance.bank_account
			WHERE tenant_id=$1 AND company_id=$2 AND status='active' AND kind IN ('checking','savings')
			ORDER BY id`, tenantID, companyID)
		if err != nil {
			return fmt.Errorf("listar contas da projeção: %w", err)
		}
		var bankSum int64
		excluded := []BankOpeningBalanceExcluded{}
		for bankRows.Next() {
			var accountID uuid.UUID
			var balanceText string
			var openingAt *string
			if err := bankRows.Scan(&accountID, &balanceText, &openingAt); err != nil {
				bankRows.Close()
				return err
			}
			cents, convErr := numericToCents(balanceText)
			if convErr != nil || cents < 0 {
				bankRows.Close()
				return ErrFinanceAmountLimitExceeded
			}
			if openingAt != nil && *openingAt <= startText {
				bankSum, err = checkedAddCents(bankSum, cents)
				if err != nil {
					bankRows.Close()
					return err
				}
				continue
			}
			if cents > 0 {
				reason := "missing_date"
				var atCopy *string
				if openingAt != nil {
					reason = "future_date"
					value := *openingAt
					atCopy = &value
				}
				excluded = append(excluded, BankOpeningBalanceExcluded{
					BankAccountID:       accountID,
					Reason:              reason,
					OpeningBalanceCents: cents,
					OpeningBalanceAt:    atCopy,
				})
			}
		}
		if err := bankRows.Err(); err != nil {
			bankRows.Close()
			return err
		}
		bankRows.Close()
		result.BankOpeningBalanceExcluded = excluded

		// Saldo das sessões de caixa ABERTAS do CNPJ (fundo + movimentos +
		// baixas em dinheiro), dívida da FIN-03D fechada na CAIXA-02.
		var openCashText string
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(sum(
				s.opening_amount
				+ COALESCE(m.total_in, 0) - COALESCE(m.total_out, 0)
				+ COALESCE(p.cash, 0)
			), 0)::text
			FROM finance.cash_session s
			JOIN finance.cash_point pt ON pt.tenant_id = s.tenant_id AND pt.id = s.point_id
			LEFT JOIN LATERAL (
				SELECT sum(amount) FILTER (WHERE kind='in') AS total_in,
				       sum(amount) FILTER (WHERE kind='out') AS total_out
				FROM finance.cash_movement
				WHERE tenant_id = s.tenant_id AND session_id = s.id
			) m ON true
			LEFT JOIN LATERAL (
				SELECT sum(amount) AS cash FROM finance.payment
				WHERE tenant_id = s.tenant_id AND session_id = s.id AND method='cash'
			) p ON true
			WHERE s.tenant_id=$1 AND pt.company_id=$2 AND s.status='open'`,
			tenantID, companyID).Scan(&openCashText); err != nil {
			return fmt.Errorf("saldo de caixa aberto: %w", err)
		}
		openCashCents, err := numericToCents(openCashText)
		if err != nil {
			return ErrFinanceAmountLimitExceeded
		}
		openingCents, err := checkedAddCents(bankSum, openCashCents)
		if err != nil {
			return err
		}
		result.OpeningBalanceCents = openingCents

		entries := []CashFlowEntry{}
		titleRows, err := tx.Query(ctx, `
			SELECT i.due_date, t.direction, i.id,
			       (i.amount - COALESCE(reduction.total,0))::text AS balance
			FROM finance.installment i
			JOIN finance.title t ON t.tenant_id = i.tenant_id AND t.id = i.title_id
			LEFT JOIN LATERAL (`+installmentPrincipalReductionSQL+`) reduction ON reduction.installment_id=i.id
			WHERE i.tenant_id=$1 AND t.company_id=$2 AND i.status IN ('open','partially_paid')
			  AND i.due_date <= $3
			  AND (i.amount - COALESCE(reduction.total,0)) > 0`,
			tenantID, companyID, endDate)
		if err != nil {
			return fmt.Errorf("listar títulos em aberto: %w", err)
		}
		for titleRows.Next() {
			var dueDate time.Time
			var direction string
			var installmentID uuid.UUID
			var balance string
			if err := titleRows.Scan(&dueDate, &direction, &installmentID, &balance); err != nil {
				titleRows.Close()
				return err
			}
			balanceCents, convErr := numericToCents(balance)
			if convErr != nil || balanceCents < 0 || balanceCents > MaxFinanceAmountCents {
				titleRows.Close()
				return ErrFinanceAmountLimitExceeded
			}
			entryDirection := "out"
			source := "title_payable"
			if direction == "receivable" {
				entryDirection = "in"
				source = "title_receivable"
			}
			entries = append(entries, CashFlowEntry{
				Date:        cashFlowClampDate(dueDate, startDate),
				Direction:   entryDirection,
				AmountCents: balanceCents,
				Source:      source,
				ReferenceID: installmentID,
			})
		}
		if err := titleRows.Err(); err != nil {
			titleRows.Close()
			return err
		}
		titleRows.Close()

		cycleRows, err := tx.Query(ctx, `
			SELECT pc.due_date, pc.id, pc.amount::text
			FROM finance.plan_cycle pc
			JOIN finance.plan_contract ct ON ct.tenant_id = pc.tenant_id AND ct.id = pc.plan_contract_id
			WHERE pc.tenant_id=$1 AND ct.company_id=$2 AND pc.status='pending' AND pc.due_date <= $3`,
			tenantID, companyID, endDate)
		if err != nil {
			return fmt.Errorf("listar ciclos pendentes: %w", err)
		}
		for cycleRows.Next() {
			var dueDate time.Time
			var cycleID uuid.UUID
			var amount string
			if err := cycleRows.Scan(&dueDate, &cycleID, &amount); err != nil {
				cycleRows.Close()
				return err
			}
			amountCents, convErr := numericToCents(amount)
			if convErr != nil || amountCents < 0 || amountCents > MaxFinanceAmountCents {
				cycleRows.Close()
				return ErrFinanceAmountLimitExceeded
			}
			entries = append(entries, CashFlowEntry{
				Date:        cashFlowClampDate(dueDate, startDate),
				Direction:   "in",
				AmountCents: amountCents,
				Source:      "plan_cycle",
				ReferenceID: cycleID,
			})
		}
		if err := cycleRows.Err(); err != nil {
			cycleRows.Close()
			return err
		}
		cycleRows.Close()
		result.Entries = entries
		return nil
	})
	if err != nil {
		return CashFlowProjection{}, err
	}

	result.DailyBalance, result.ClosingBalanceCents, err = cashFlowAccumulate(result.StartDate, result.HorizonDays, result.OpeningBalanceCents, result.Entries)
	if err != nil {
		return CashFlowProjection{}, err
	}
	return result, nil
}

// cashFlowStartDate fixa o dia 1 do horizonte no dia civil de
// America/Sao_Paulo (ADR 0058 §2.2/§7). Usar o dia UTC faria o horizonte
// saltar para o dia seguinte às 21:00 BRT.
func cashFlowStartDate(now time.Time) time.Time {
	return civilDate(now)
}

// cashFlowClampDate empurra datas vencidas (antes do início do horizonte)
// para o dia 1 do horizonte, nunca para o futuro (AC-18).
func cashFlowClampDate(due, start time.Time) time.Time {
	if due.Before(start) {
		return start
	}
	return due
}

func cashFlowAccumulate(start time.Time, horizonDays int, openingCents int64, entries []CashFlowEntry) ([]CashFlowDailyBalance, int64, error) {
	if openingCents < -MaxFinanceAmountCents || openingCents > MaxFinanceAmountCents {
		return nil, 0, ErrFinanceAmountLimitExceeded
	}
	net := make(map[string]int64, len(entries))
	for _, entry := range entries {
		if entry.AmountCents < 0 || entry.AmountCents > MaxFinanceAmountCents {
			return nil, 0, ErrFinanceAmountLimitExceeded
		}
		signed := entry.AmountCents
		if entry.Direction == "out" {
			signed = -signed
		}
		key := entry.Date.Format(cashFlowDateLayout)
		updated, err := checkedAddCents(net[key], signed)
		if err != nil {
			return nil, 0, err
		}
		net[key] = updated
	}
	balances := make([]CashFlowDailyBalance, 0, horizonDays)
	running := openingCents
	for i := 0; i < horizonDays; i++ {
		day := start.AddDate(0, 0, i)
		var err error
		running, err = checkedAddCents(running, net[day.Format(cashFlowDateLayout)])
		if err != nil {
			return nil, 0, err
		}
		balances = append(balances, CashFlowDailyBalance{Date: day, BalanceCents: running})
	}
	return balances, running, nil
}
