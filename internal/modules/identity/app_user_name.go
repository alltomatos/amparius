package identity

import (
	"context"
	"fmt"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// AppUserNames é o serviço público do módulo Identity para outros módulos
// resolverem nome de usuário sem JOIN/SELECT direto em identity.app_user
// (AGENTS.md §4). O tenant vem do contexto (db.WithTenant); tenantID precisa
// bater com ele, senão o pedido é negado (fail-closed) em vez de vazar dados
// de outro tenant. ids inexistentes ou de outro tenant são omitidos do mapa.
func (r *Repository) AppUserNames(ctx context.Context, tenantID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	result := map[uuid.UUID]string{}
	if len(ids) == 0 {
		return result, nil
	}
	ctxTenant, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if ctxTenant != tenantID {
		return result, nil
	}
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, COALESCE(name,'') FROM identity.app_user WHERE tenant_id = $1 AND id = ANY($2)`, tenantID, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var name string
			if err := rows.Scan(&id, &name); err != nil {
				return err
			}
			result[id] = name
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("resolver nomes de usuário: %w", err)
	}
	return result, nil
}
