package finance

import (
	"context"
	"errors"
	"fmt"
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

// CashFlowProjection é o fluxo de caixa projetado por CNPJ (ADR 0058 §7).
// Calculado sob demanda, nunca persistido (AC-20): repetir a consulta com os
// mesmos dados devolve o mesmo resultado.
type CashFlowProjection struct {
	CompanyID            uuid.UUID
	HorizonDays          int
	StartDate            time.Time
	OpeningBalanceCents  int64
	BankBalanceAvailable bool
	Entries              []CashFlowEntry
	DailyBalance         []CashFlowDailyBalance
	ClosingBalanceCents  int64
}

// ProjectCashFlow calcula a projeção de caixa de um CNPJ pelo horizonte
// configurado (ou pelo override explícito). Composição (D8, AC-18/19/20):
// saldo inicial (bank_account.opening_balance das contas da empresa) +
// títulos em aberto (AP/AR, atrasados entram no dia 1) + ciclos pending de
// plan_cycle (billed já tem título, não soma de novo). Somente leitura: não
// grava em nenhuma tabela.
func (r *Repository) ProjectCashFlow(ctx context.Context, companyID uuid.UUID, horizonOverride *int) (CashFlowProjection, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return CashFlowProjection{}, err
	}
	if companyID == uuid.Nil {
		return CashFlowProjection{}, fmt.Errorf("%w: company_id é obrigatório", ErrInvalidHTTPFinanceRequest)
	}
	if err := requireFinanceCompany(ctx, companyID); err != nil {
		return CashFlowProjection{}, err
	}
	if horizonOverride != nil && (*horizonOverride < 1 || *horizonOverride > 365) {
		return CashFlowProjection{}, fmt.Errorf("%w: horizon_days deve estar entre 1 e 365", ErrInvalidHTTPFinanceRequest)
	}

	result := CashFlowProjection{CompanyID: companyID, BankBalanceAvailable: true}
	startDate := cashFlowStartDate(time.Now())
	result.StartDate = startDate

	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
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

		var openingBalance string
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(sum(opening_balance),0)::text FROM finance.bank_account
			 WHERE tenant_id=$1 AND company_id=$2 AND opening_balance_at IS NOT NULL AND opening_balance_at <= $3`,
			tenantID, companyID, startDate).Scan(&openingBalance); err != nil {
			return fmt.Errorf("saldo inicial de caixa: %w", err)
		}
		openingCents, err := numericToCents(openingBalance)
		if err != nil {
			return fmt.Errorf("converter saldo inicial: %w", err)
		}
		// Saldo das sessões de caixa ABERTAS do CNPJ (fundo + movimentos +
		// baixas em dinheiro), dívida da FIN-03D fechada na CAIXA-02: o
		// dinheiro em custódia na loja entra no saldo inicial do horizonte.
		var openCashCents int64
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(sum(
				s.opening_amount
				+ COALESCE(m.total_in, 0) - COALESCE(m.total_out, 0)
				+ COALESCE(p.cash, 0)
			) * 100, 0)::bigint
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
			tenantID, companyID).Scan(&openCashCents); err != nil {
			return fmt.Errorf("saldo de caixa aberto: %w", err)
		}
		result.OpeningBalanceCents = openingCents + openCashCents

		titleRows, err := tx.Query(ctx, `
			SELECT i.due_date, t.direction, i.id,
			       (i.amount - COALESCE(sum(p.principal_amount),0))::text AS balance
			FROM finance.installment i
			JOIN finance.title t ON t.tenant_id = i.tenant_id AND t.id = i.title_id
			LEFT JOIN finance.payment p ON p.tenant_id = i.tenant_id AND p.installment_id = i.id
			WHERE i.tenant_id=$1 AND t.company_id=$2 AND i.status IN ('open','partially_paid')
			  AND i.due_date <= $3
			GROUP BY i.id, i.due_date, t.direction, i.amount
			HAVING (i.amount - COALESCE(sum(p.principal_amount),0)) > 0`,
			tenantID, companyID, endDate)
		if err != nil {
			return fmt.Errorf("listar títulos em aberto: %w", err)
		}
		defer titleRows.Close()
		for titleRows.Next() {
			var dueDate time.Time
			var direction string
			var installmentID uuid.UUID
			var balance string
			if err := titleRows.Scan(&dueDate, &direction, &installmentID, &balance); err != nil {
				return err
			}
			balanceCents, err := numericToCents(balance)
			if err != nil {
				return fmt.Errorf("converter saldo de parcela: %w", err)
			}
			entryDirection := "out"
			source := "title_payable"
			if direction == "receivable" {
				entryDirection = "in"
				source = "title_receivable"
			}
			result.Entries = append(result.Entries, CashFlowEntry{
				Date:        cashFlowClampDate(dueDate, startDate),
				Direction:   entryDirection,
				AmountCents: balanceCents,
				Source:      source,
				ReferenceID: installmentID,
			})
		}
		if err := titleRows.Err(); err != nil {
			return err
		}

		cycleRows, err := tx.Query(ctx, `
			SELECT pc.due_date, pc.id, pc.amount::text
			FROM finance.plan_cycle pc
			JOIN finance.plan_contract ct ON ct.tenant_id = pc.tenant_id AND ct.id = pc.plan_contract_id
			WHERE pc.tenant_id=$1 AND ct.company_id=$2 AND pc.status='pending' AND pc.due_date <= $3`,
			tenantID, companyID, endDate)
		if err != nil {
			return fmt.Errorf("listar ciclos pendentes: %w", err)
		}
		defer cycleRows.Close()
		for cycleRows.Next() {
			var dueDate time.Time
			var cycleID uuid.UUID
			var amount string
			if err := cycleRows.Scan(&dueDate, &cycleID, &amount); err != nil {
				return err
			}
			amountCents, err := numericToCents(amount)
			if err != nil {
				return fmt.Errorf("converter valor do ciclo: %w", err)
			}
			result.Entries = append(result.Entries, CashFlowEntry{
				Date:        cashFlowClampDate(dueDate, startDate),
				Direction:   "in",
				AmountCents: amountCents,
				Source:      "plan_cycle",
				ReferenceID: cycleID,
			})
		}
		return cycleRows.Err()
	})
	if err != nil {
		return CashFlowProjection{}, err
	}

	result.DailyBalance, result.ClosingBalanceCents = cashFlowAccumulate(result.StartDate, result.HorizonDays, result.OpeningBalanceCents, result.Entries)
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

func cashFlowAccumulate(start time.Time, horizonDays int, openingCents int64, entries []CashFlowEntry) ([]CashFlowDailyBalance, int64) {
	net := make(map[string]int64, len(entries))
	for _, entry := range entries {
		key := entry.Date.Format(cashFlowDateLayout)
		if entry.Direction == "out" {
			net[key] -= entry.AmountCents
		} else {
			net[key] += entry.AmountCents
		}
	}
	balances := make([]CashFlowDailyBalance, 0, horizonDays)
	running := openingCents
	for i := 0; i < horizonDays; i++ {
		day := start.AddDate(0, 0, i)
		running += net[day.Format(cashFlowDateLayout)]
		balances = append(balances, CashFlowDailyBalance{Date: day, BalanceCents: running})
	}
	return balances, running
}
