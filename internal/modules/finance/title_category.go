package finance

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/alltomatos/amparius/internal/platform/audit"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const titleCategoryReclassificationCounter = "amparius_finance_title_category_reclassifications_total"

var errCategoryInactive = errors.New("categoria inativa")
var errTitleCancelled = errors.New("titulo cancelado")

const categoryTitleProjection = `t.id,t.tenant_id,COALESCE(t.company_id,'00000000-0000-0000-0000-000000000000'::uuid),
 COALESCE(t.party_id,'00000000-0000-0000-0000-000000000000'::uuid),
 COALESCE(t.cost_center_id,'00000000-0000-0000-0000-000000000000'::uuid),
 t.direction,t.amount::text,t.due_date,t.status,t.origin,COALESCE(t.description,''),COALESCE(t.idempotency_key,''),t.version,
 t.category_id,c.name,c.status,cc.name,cc.status FROM finance.title t
 LEFT JOIN finance.category c ON c.tenant_id=t.tenant_id AND c.id=t.category_id
 LEFT JOIN finance.cost_center cc ON cc.tenant_id=t.tenant_id AND cc.company_id=t.company_id AND cc.id=t.cost_center_id`

func readCategorizedTitle(ctx context.Context, tx pgx.Tx, tenantID, titleID uuid.UUID) (Title, error) {
	return scanTitle(tx.QueryRow(ctx, "SELECT "+categoryTitleProjection+" WHERE t.tenant_id=$1 AND t.id=$2", tenantID, titleID))
}

func lockTitleCategory(ctx context.Context, tx pgx.Tx, tenantID, companyID, categoryID uuid.UUID) (*string, error) {
	if categoryID == uuid.Nil {
		return nil, nil
	}
	var company *uuid.UUID
	var status, name string
	err := tx.QueryRow(ctx, `SELECT company_id,status,name FROM finance.category
 WHERE tenant_id=$1 AND id=$2 FOR SHARE`, tenantID, categoryID).Scan(&company, &status, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if company != nil {
		if err := requireFinanceVisibility(ctx, *company); err != nil {
			return nil, err
		}
		if *company != companyID {
			return nil, ErrFinanceScopeDenied
		}
	}
	if status == "inactive" {
		return nil, errCategoryInactive
	}
	return &name, nil
}

func (r *Repository) ReclassifyTitleCategory(ctx context.Context, key string, titleID, categoryID uuid.UUID, expectedVersion int, reason string) (Title, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return Title{}, err
	}
	key, err = idempotencyKey(key)
	if err != nil {
		return Title{}, err
	}
	reason = strings.TrimSpace(reason)
	if expectedVersion <= 0 || !reasonCodePattern.MatchString(reason) {
		return Title{}, ErrInvalidHTTPFinanceRequest
	}
	var result Title
	mutated := false
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := requireTitleScope(ctx, tx, tenantID, titleID); err != nil {
			return err
		}
		if err := validateCategoryDomain(ctx, tx, "finance_category_reclass_reason", reason, "reason_code"); err != nil {
			return err
		}
		if err := lockFinanceKey(ctx, tx, tenantID, "title-category-reclassify", key); err != nil {
			return err
		}
		var replayID uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id FROM finance.title WHERE tenant_id=$1 AND category_reclass_idempotency_key=$2`, tenantID, key).Scan(&replayID)
		if err == nil {
			if replayID != titleID {
				return ErrIdempotencyConflict
			}
			result, err = readCategorizedTitle(ctx, tx, tenantID, titleID)
			if err != nil {
				return err
			}
			if result.CategoryID != categoryID {
				return ErrIdempotencyConflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		before, err := readCategorizedTitle(ctx, tx, tenantID, titleID)
		if err != nil {
			return err
		}
		if before.Status == "cancelled" {
			return errTitleCancelled
		}
		if before.Version != expectedVersion {
			return ErrVersionConflict
		}
		if _, err := lockTitleCategory(ctx, tx, tenantID, before.CompanyID, categoryID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE finance.title SET category_id=$1,category_reclass_idempotency_key=$2,
   updated_at=statement_timestamp(),version=version+1 WHERE tenant_id=$3 AND id=$4 AND version=$5`,
			optionalUUID(categoryID), key, tenantID, titleID, expectedVersion)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrVersionConflict
		}
		result, err = readCategorizedTitle(ctx, tx, tenantID, titleID)
		if err != nil {
			return err
		}
		detail, err := json.Marshal(map[string]any{
			"before":      map[string]any{"category_id": optionalUUID(before.CategoryID)},
			"after":       map[string]any{"category_id": optionalUUID(categoryID)},
			"reason_code": reason, "expected_version": expectedVersion, "version": result.Version,
		})
		if err != nil {
			return err
		}
		_, err = audit.AppendTx(ctx, tx, audit.Entry{Action: "finance.title.category_reclassified", ResourceType: "finance.title",
			ResourceID: titleID, Outcome: audit.OutcomeSuccess, Detail: detail, RetentionUntil: time.Now().UTC().Add(financeAuditRetention)})
		mutated = err == nil
		return err
	})
	if err == nil && mutated && r.metrics != nil {
		r.metrics.AddCounter(titleCategoryReclassificationCounter, nil, 1)
	}
	return result, err
}

func (h productionHandler) reclassifyTitleCategory(w http.ResponseWriter, r *http.Request) {
	payload, err := decodeFinanceBody[struct {
		CategoryID      json.RawMessage `json:"category_id"`
		ReasonCode      string          `json:"reason_code"`
		ExpectedVersion int             `json:"expected_version"`
	}](w, r)
	id, idErr := uuid.Parse(r.PathValue("id"))
	var categoryID *uuid.UUID
	if err != nil || idErr != nil || id == uuid.Nil || json.Unmarshal(payload.CategoryID, &categoryID) != nil || (categoryID != nil && *categoryID == uuid.Nil) {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	target := uuid.Nil
	if categoryID != nil {
		target = *categoryID
	}
	title, err := h.service.ReclassifyTitleCategory(r.Context(), r.Header.Get("Idempotency-Key"), id, target, payload.ExpectedVersion, payload.ReasonCode)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, titleResponse(title))
}
