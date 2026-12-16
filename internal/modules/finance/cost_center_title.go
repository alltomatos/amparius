package finance

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var ErrFinanceCompanyMismatch = errors.New("empresa ativa diverge da empresa do título")

type financeCompanyMismatch struct{ companyID uuid.UUID }

func (e financeCompanyMismatch) Error() string { return ErrFinanceCompanyMismatch.Error() }
func (e financeCompanyMismatch) Unwrap() error { return ErrFinanceCompanyMismatch }

type costCenterCompanyAccess interface {
	auth.EffectivePermissionLister
	CompanyBelongsToTenant(context.Context, uuid.UUID, uuid.UUID) (bool, error)
}

func WithCostCenterCompanyAccess(access costCenterCompanyAccess) RepositoryOption {
	return func(r *Repository) { r.costCenterAccess = access }
}

type CostCenterListItem struct {
	ID        uuid.UUID `json:"id"`
	CompanyID uuid.UUID `json:"company_id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	Version   int       `json:"version"`
}

func (r *Repository) canReadCostCenterCompany(ctx context.Context, tenantID, companyID uuid.UUID) (bool, error) {
	principal, err := auth.PrincipalFromContext(ctx)
	if err != nil || principal.TenantID != tenantID || r.costCenterAccess == nil {
		return false, nil
	}
	grants, err := r.costCenterAccess.ListEffectivePermissions(ctx, tenantID, principal.UserID, companyID)
	if err != nil {
		return false, err
	}
	for _, grant := range grants {
		if grant.ModuleCode == "finance" && grant.Action == "read" && grant.RecordScope == auth.RecordScopeAll {
			return true, nil
		}
	}
	return false, nil
}

func (r *Repository) ListCostCenters(ctx context.Context, companyID uuid.UUID, status string, limit, offset int) ([]CostCenterListItem, error) {
	if companyID == uuid.Nil || (status != "" && status != "active" && status != "inactive") || limit < 1 || limit > 101 || offset < 0 {
		return nil, ErrInvalidHTTPFinanceRequest
	}
	if err := requireFinanceVisibility(ctx, companyID); err != nil {
		return nil, err
	}
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if r.costCenterAccess == nil {
		return nil, errors.New("resolução de empresa indisponível")
	}
	exists, err := r.costCenterAccess.CompanyBelongsToTenant(ctx, tenantID, companyID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotFound
	}
	allowed, err := r.canReadCostCenterCompany(ctx, tenantID, companyID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrFinanceScopeDenied
	}
	items := []CostCenterListItem{}
	err = r.database.WithTenantReadTx(db.WithCompany(ctx, companyID), func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id,company_id,code,name,status,version FROM finance.cost_center
    WHERE tenant_id=$1 AND company_id=$2 AND ($3='' OR status=$3)
    ORDER BY code,name,id LIMIT $4 OFFSET $5`, tenantID, companyID, status, limit, offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item CostCenterListItem
			if err := rows.Scan(&item.ID, &item.CompanyID, &item.Code, &item.Name, &item.Status, &item.Version); err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	})
	return items, err
}

func readTitleCostCenter(ctx context.Context, tx pgx.Tx, tenantID, companyID, centerID uuid.UUID) (*string, *string, error) {
	if centerID == uuid.Nil {
		return nil, nil, nil
	}
	var name, status string
	err := tx.QueryRow(ctx, `SELECT name,status FROM finance.cost_center WHERE tenant_id=$1 AND company_id=$2 AND id=$3`, tenantID, companyID, centerID).Scan(&name, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	return &name, &status, nil
}

func (r *Repository) resolveOtherCompanyCostCenters(ctx context.Context, tenantID uuid.UUID, titles []Title) {
	active, _ := db.CompanyFromContext(ctx)
	byCompany := make(map[uuid.UUID][]int)
	for i, t := range titles {
		if t.CompanyID != uuid.Nil && t.CompanyID != active && t.CostCenterID != uuid.Nil {
			byCompany[t.CompanyID] = append(byCompany[t.CompanyID], i)
		}
	}
	for company, indices := range byCompany {
		allowed, err := r.canReadCostCenterCompany(ctx, tenantID, company)
		if err != nil || !allowed {
			continue
		}
		ids := make([]uuid.UUID, 0, len(indices))
		for _, i := range indices {
			ids = append(ids, titles[i].CostCenterID)
		}
		labels, err := r.costCenterLabels(ctx, tenantID, company, ids)
		if err != nil {
			continue
		}
		for _, i := range indices {
			if value, ok := labels[titles[i].CostCenterID]; ok {
				titles[i].CostCenterName = &value.name
				titles[i].CostCenterStatus = &value.status
			}
		}
	}
}

type costCenterLabel struct{ name, status string }

func (r *Repository) costCenterLabels(ctx context.Context, tenantID, companyID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]costCenterLabel, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	labels := make(map[uuid.UUID]costCenterLabel)
	err := r.database.WithTenantReadTx(db.WithCompany(ctx, companyID), func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id,name,status FROM finance.cost_center WHERE tenant_id=$1 AND company_id=$2 AND id=ANY($3)`, tenantID, companyID, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var label costCenterLabel
			if err := rows.Scan(&id, &label.name, &label.status); err != nil {
				return err
			}
			labels[id] = label
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return labels, nil
}

func (h productionHandler) listCostCenters(w http.ResponseWriter, r *http.Request) {
	companyID, err := uuid.Parse(r.URL.Query().Get("company_id"))
	limit, offset, pageErr := categoryPage(r)
	if err != nil || companyID == uuid.Nil || pageErr != nil {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	items, err := h.service.ListCostCenters(r.Context(), companyID, r.URL.Query().Get("status"), limit+1, offset)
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

func validateTitleCostCenter(ctx context.Context, tx pgx.Tx, title *Title) error {
	if title.CostCenterID == uuid.Nil {
		return nil
	}
	active, _ := db.CompanyFromContext(ctx)
	if active != title.CompanyID {
		return financeCompanyMismatch{companyID: title.CompanyID}
	}
	name, status, err := readTitleCostCenter(ctx, tx, title.TenantID, title.CompanyID, title.CostCenterID)
	if err != nil {
		return fmt.Errorf("validar centro de custo do título: %w", err)
	}
	title.CostCenterName, title.CostCenterStatus = name, status
	return nil
}
