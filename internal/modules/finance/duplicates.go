package finance

import (
	"context"
	"fmt"
	"time"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// duplicateTitleMaxIDs limita quantos ids a consulta consultiva devolve. O
// count continua sendo o total no escopo, para a tela decidir o aviso sem
// carregar a lista inteira.
const duplicateTitleMaxIDs = 10

// TitleDuplicateFilter é a chave consultiva do aviso de duplicata da criação
// manual (FIN-UI-05 #264): mesma contraparte, mesmo valor em centavos e mesmo
// vencimento dentro da direção e do escopo autorizado.
type TitleDuplicateFilter struct {
	PartyID     uuid.UUID
	AmountCents int64
	DueDate     time.Time
	Direction   string
}

// TitleDuplicateResult é a resposta mínima do aviso: total no escopo, até
// duplicateTitleMaxIDs ids opacos e se houve corte. Sem nome, documento ou
// qualquer outro dado da contraparte.
type TitleDuplicateResult struct {
	Count     int
	TitleIDs  []uuid.UUID
	Truncated bool
}

// FindDuplicateTitles responde ao aviso NÃO BLOQUEANTE de duplicata. A
// consulta é somente leitura e nunca impede a criação: apenas informa títulos
// com a mesma contraparte, valor e vencimento que o usuário pode ver.
//
// Visibilidade segue a #261: global consulta o tenant inteiro (inclusive
// legado sem CNPJ); restrito consulta exatamente os CNPJs permitidos e nunca
// o balde sem CNPJ; restrito vazio não encontra nada; sem escopo resolvido a
// consulta falha fechada. RLS garante que nenhuma linha de outro tenant é
// considerada. Títulos cancelados não entram no aviso; títulos pagos/baixados
// entram (decisão de 11/12/2026: o aviso é consultivo).
func (r *Repository) FindDuplicateTitles(ctx context.Context, filter TitleDuplicateFilter) (TitleDuplicateResult, error) {
	if filter.PartyID == uuid.Nil || filter.AmountCents < 0 || filter.DueDate.IsZero() {
		return TitleDuplicateResult{}, ErrInvalidDuplicateQuery
	}
	switch filter.Direction {
	case "payable", "receivable":
	default:
		return TitleDuplicateResult{}, ErrInvalidDuplicateQuery
	}
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return TitleDuplicateResult{}, err
	}
	result := TitleDuplicateResult{TitleIDs: []uuid.UUID{}}
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		scopeCompanyIDs, err := financeScopeFilter(ctx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT id, (count(*) OVER ())::int
			FROM finance.title
			WHERE tenant_id=$1
			  AND party_id=$2
			  AND direction=$3
			  AND status <> 'cancelled'
			  AND (amount * 100)::bigint = $4
			  AND due_date = $5::date
			  AND ($6::uuid[] IS NULL OR company_id = ANY($6))
			ORDER BY created_at DESC, id DESC
			LIMIT $7`,
			tenantID, filter.PartyID, filter.Direction, filter.AmountCents, filter.DueDate, scopeCompanyIDs, duplicateTitleMaxIDs)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id, &result.Count); err != nil {
				return err
			}
			result.TitleIDs = append(result.TitleIDs, id)
		}
		return rows.Err()
	})
	if err != nil {
		return TitleDuplicateResult{}, fmt.Errorf("consultar duplicatas de título: %w", err)
	}
	result.Truncated = result.Count > len(result.TitleIDs)
	return result, nil
}
