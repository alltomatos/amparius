package finance

import (
	"context"
	"net/http"
	"time"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const costCenterReclassifiedAction = "finance.title.cost_center_reclassified"

type CostCenterHistoryItem struct {
	OccurredAt            time.Time  `json:"occurred_at"`
	ActorUserID           *uuid.UUID `json:"actor_user_id"`
	ActorName             string     `json:"actor_name"`
	BeforeCostCenterID    *uuid.UUID `json:"before_cost_center_id"`
	BeforeCostCenterName  *string    `json:"before_cost_center_name"`
	AfterCostCenterID     *uuid.UUID `json:"after_cost_center_id"`
	AfterCostCenterName   *string    `json:"after_cost_center_name"`
	AfterCostCenterStatus *string    `json:"after_cost_center_status"`
	ReasonCode            string     `json:"reason_code"`
}

func (r *Repository) ListTitleCostCenterHistory(ctx context.Context, titleID uuid.UUID, limit, offset int) ([]CostCenterHistoryItem, *int, error) {
	if titleID == uuid.Nil || limit < 1 || limit > 100 || offset < 0 {
		return nil, nil, ErrInvalidHTTPFinanceRequest
	}
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, nil, err
	}
	var companyID uuid.UUID
	err = r.database.WithTenantReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		companyID, err = titleCompanyInScope(ctx, tx, tenantID, titleID)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	if companyID == uuid.Nil {
		return nil, nil, ErrNotFound
	}
	// O resolvedor Identity abre sua própria transação.
	allowed, err := r.canReadCostCenterCompany(ctx, tenantID, companyID)
	if err != nil {
		return nil, nil, err
	}
	if !allowed {
		return nil, nil, ErrNotFound
	}

	items := make([]CostCenterHistoryItem, 0, limit)
	err = r.database.WithTenantReadTx(db.WithCompany(ctx, companyID), func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT occurred_at,actor_user_id,
   COALESCE(detail->>'before_cost_center_id',''),COALESCE(detail->>'after_cost_center_id',''),COALESCE(detail->>'reason_code','')
   FROM audit.log
   WHERE tenant_id=$1 AND resource_type='finance.title' AND resource_id=$2
     AND action=$3 AND outcome='success'
   ORDER BY occurred_at DESC,id DESC LIMIT $4 OFFSET $5`, tenantID, titleID, costCenterReclassifiedAction, limit+1, offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item CostCenterHistoryItem
			var before, after string
			if err := rows.Scan(&item.OccurredAt, &item.ActorUserID, &before, &after, &item.ReasonCode); err != nil {
				return err
			}
			item.OccurredAt = item.OccurredAt.UTC()
			item.BeforeCostCenterID = historyCenterID(before)
			item.AfterCostCenterID = historyCenterID(after)
			items = append(items, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, nil, err
	}
	var nextOffset *int
	if len(items) > limit {
		next := offset + limit
		nextOffset = &next
		items = items[:limit]
	}
	r.resolveCostCenterHistoryLabels(ctx, tenantID, companyID, items)
	return items, nextOffset, nil
}

func historyCenterID(value string) *uuid.UUID {
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil {
		return nil
	}
	return &id
}

func (r *Repository) resolveCostCenterHistoryLabels(ctx context.Context, tenantID, companyID uuid.UUID, items []CostCenterHistoryItem) {
	actorIDs := make([]uuid.UUID, 0, len(items))
	centerIDs := make([]uuid.UUID, 0, 2*len(items))
	for _, item := range items {
		if item.ActorUserID != nil {
			actorIDs = append(actorIDs, *item.ActorUserID)
		}
		if item.BeforeCostCenterID != nil {
			centerIDs = append(centerIDs, *item.BeforeCostCenterID)
		}
		if item.AfterCostCenterID != nil {
			centerIDs = append(centerIDs, *item.AfterCostCenterID)
		}
	}
	actorNames := r.appUserNamesOrEmpty(ctx, tenantID, actorIDs, "cost_center_history")
	labels, _ := r.costCenterLabels(ctx, tenantID, companyID, centerIDs)
	for i := range items {
		item := &items[i]
		if item.ActorUserID != nil {
			item.ActorName = actorNames[*item.ActorUserID]
		}
		if item.BeforeCostCenterID != nil {
			if label, ok := labels[*item.BeforeCostCenterID]; ok {
				item.BeforeCostCenterName = &label.name
			}
		}
		if item.AfterCostCenterID != nil {
			if label, ok := labels[*item.AfterCostCenterID]; ok {
				item.AfterCostCenterName = &label.name
				item.AfterCostCenterStatus = &label.status
			}
		}
	}
}

func (h productionHandler) listTitleCostCenterHistory(w http.ResponseWriter, r *http.Request) {
	titleID, err := uuid.Parse(r.PathValue("id"))
	limit, offset, pageErr := categoryPage(r)
	if err != nil || titleID == uuid.Nil || pageErr != nil {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	items, nextOffset, err := h.service.ListTitleCostCenterHistory(r.Context(), titleID, limit, offset)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, map[string]any{"items": items, "next_offset": nextOffset})
}
