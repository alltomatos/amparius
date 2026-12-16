package finance

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/alltomatos/amparius/internal/platform/audit"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/text/unicode/norm"
)

type Category struct {
	origin        string
	ID            uuid.UUID  `json:"id"`
	CompanyID     *uuid.UUID `json:"company_id"`
	Code          string     `json:"code"`
	Name          string     `json:"name"`
	DirectionHint string     `json:"direction_hint"`
	Status        string     `json:"status"`
	DisplayOrder  int        `json:"display_order"`
	Version       int        `json:"version"`
}

type categoryCreate struct {
	CompanyID     *uuid.UUID `json:"company_id"`
	Name          string     `json:"name"`
	DirectionHint string     `json:"direction_hint"`
}

type categoryPatch struct {
	Name            *string `json:"name"`
	Status          *string `json:"status"`
	ExpectedVersion int     `json:"expected_version"`
}

const categoryColumns = "id, company_id, code, name, direction_hint, status, display_order, version, origin"

var categorySlugSeparator = regexp.MustCompile("[^a-z0-9]+")

const categoryMutationCounter = "amparius_finance_category_mutations_total"

var errCategoryConflict = errors.New("categoria em conflito")

func (c *Category) scan(row pgx.Row) error {
	return row.Scan(&c.ID, &c.CompanyID, &c.Code, &c.Name, &c.DirectionHint, &c.Status, &c.DisplayOrder, &c.Version, &c.origin)
}

func categorySlug(name string) string {
	normalized := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFD.String(strings.ToLower(name)))
	slug := strings.Trim(categorySlugSeparator.ReplaceAllString(normalized, "_"), "_")
	if slug == "" {
		return "categoria"
	}
	return slug
}

func validateCategoryDomain(ctx context.Context, tx pgx.Tx, domain, value, field string) error {
	_, err := tx.Exec(ctx, "SELECT finance.assert_domain_value($1,$2,$3)", domain, value, field)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "P0001" {
		return ErrInvalidHTTPFinanceRequest
	}
	return err
}

func (r *Repository) ListCategories(ctx context.Context, company *uuid.UUID, status string, limit, offset int) ([]Category, error) {
	tenant, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := financeScopeFilter(ctx)
	if err != nil {
		return nil, err
	}
	items := []Category{}
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if status != "" {
			if err := validateCategoryDomain(ctx, tx, "finance_category_status", status, "status"); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, "SELECT "+categoryColumns+`
   FROM finance.category WHERE tenant_id=$1
   AND (company_id IS NULL OR (($2::uuid[] IS NULL OR company_id=ANY($2))
     AND ($3::uuid IS NULL OR company_id=$3)))
   AND ($4='' OR status=$4)
   ORDER BY display_order,name,id LIMIT $5 OFFSET $6`, tenant, scope, company, status, limit, offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item Category
			if err := item.scan(rows); err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	})
	return items, err
}

func (r *Repository) CreateCategory(ctx context.Context, input categoryCreate) (Category, bool, error) {
	tenant, err := db.TenantFromContext(ctx)
	if err != nil {
		return Category{}, false, err
	}
	input.Name = strings.TrimSpace(input.Name)
	if !validCategoryLabel(input.Name) || (input.CompanyID != nil && *input.CompanyID == uuid.Nil) {
		return Category{}, false, ErrInvalidHTTPFinanceRequest
	}
	if input.CompanyID == nil {
		if err := requireFinanceCompany(ctx, uuid.Nil); err != nil {
			return Category{}, false, err
		}
	} else if err := requireFinanceVisibility(ctx, *input.CompanyID); err != nil {
		return Category{}, false, err
	}
	var item Category
	created := false
	slug := categorySlug(input.Name)
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := validateCategoryDomain(ctx, tx, "finance_category_direction", input.DirectionHint, "direction_hint"); err != nil {
			return err
		}
		for attempt := 1; ; attempt++ {
			suffix := ""
			if attempt > 1 {
				suffix = "_" + strconv.Itoa(attempt)
			}
			code := strings.TrimRight(slug[:min(len(slug), 63-len(suffix))], "_") + suffix
			err := item.scan(tx.QueryRow(ctx, `INSERT INTO finance.category (tenant_id,company_id,code,name,direction_hint)
    VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING RETURNING `+categoryColumns, tenant, input.CompanyID, code, input.Name, input.DirectionHint))
			if err == nil {
				created = true
				return auditCategory(ctx, tx, tenant, "created", nil, item)
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				var pgErr *pgconn.PgError
				if errors.As(err, &pgErr) && pgErr.ConstraintName == "category_tenant_company_fk" {
					return ErrNotFound
				}
				return err
			}
			// Read the winner in a fresh statement after the unique index resolves the race.
			err = item.scan(tx.QueryRow(ctx, "SELECT "+categoryColumns+`
    FROM finance.category WHERE tenant_id=$1 AND company_id IS NOT DISTINCT FROM $2::uuid
    AND lower(name)=lower($3) FOR SHARE`, tenant, input.CompanyID, input.Name))
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			if item.Name != input.Name || item.Status != "active" || item.DirectionHint != input.DirectionHint {
				return errCategoryConflict
			}
			return nil
		}
	})
	if err == nil && created && r.metrics != nil {
		r.metrics.AddCounter(categoryMutationCounter, map[string]string{"action": "created"}, 1)
	}
	return item, created, err
}

func (r *Repository) UpdateCategory(ctx context.Context, id uuid.UUID, input categoryPatch) (Category, error) {
	tenant, err := db.TenantFromContext(ctx)
	if err != nil {
		return Category{}, err
	}
	if _, err := resolvedFinanceScope(ctx); err != nil {
		return Category{}, err
	}
	if input.ExpectedVersion <= 0 || (input.Name == nil && input.Status == nil) {
		return Category{}, ErrInvalidHTTPFinanceRequest
	}
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if !validCategoryLabel(name) {
			return Category{}, ErrInvalidHTTPFinanceRequest
		}
		input.Name = &name
	}
	var item Category
	renamed := false
	statusAction := ""
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var before Category
		err := before.scan(tx.QueryRow(ctx, "SELECT "+categoryColumns+" FROM finance.category WHERE tenant_id=$1 AND id=$2 FOR UPDATE", tenant, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if before.CompanyID == nil {
			if err := requireFinanceCompany(ctx, uuid.Nil); err != nil {
				return err
			}
		} else if err := requireFinanceVisibility(ctx, *before.CompanyID); err != nil {
			return err
		}
		if before.Version != input.ExpectedVersion {
			return ErrVersionConflict
		}
		if input.Status != nil {
			if err := validateCategoryDomain(ctx, tx, "finance_category_status", *input.Status, "status"); err != nil {
				return err
			}
		}
		err = item.scan(tx.QueryRow(ctx, `UPDATE finance.category SET name=COALESCE($3,name), status=COALESCE($4,status),
   version=version+1,updated_at=statement_timestamp() WHERE tenant_id=$1 AND id=$2 RETURNING `+categoryColumns, tenant, id, input.Name, input.Status))
		if err != nil {
			return err
		}
		if item.Name != before.Name {
			renamed = true
			if err := auditCategory(ctx, tx, tenant, "renamed", &before, item); err != nil {
				return err
			}
		}
		if item.Status != before.Status {
			action := "deactivated"
			if item.Status == "active" {
				action = "reactivated"
			}
			statusAction = action
			return auditCategory(ctx, tx, tenant, action, &before, item)
		}
		return nil
	})
	if err == nil && r.metrics != nil {
		if renamed {
			r.metrics.AddCounter(categoryMutationCounter, map[string]string{"action": "renamed"}, 1)
		}
		if statusAction != "" {
			r.metrics.AddCounter(categoryMutationCounter, map[string]string{"action": statusAction}, 1)
		}
	}
	return item, err
}

func validCategoryLabel(label string) bool {
	if label == "" || strings.ContainsAny(label, "@\x00") || utf8.RuneCountInString(label) > 256 {
		return false
	}
	// audit.ValidateDetail classifica caracteres Unicode e a guarda SQL usa ASCII.
	var asciiDigits, unicodeDigits int
	var hasASCIILetter, hasUnicodeLetter bool
	for _, r := range label {
		hasASCIILetter = hasASCIILetter || ('A' <= r && r <= 'Z') || ('a' <= r && r <= 'z')
		hasUnicodeLetter = hasUnicodeLetter || unicode.IsLetter(r)
		if '0' <= r && r <= '9' {
			asciiDigits++
		}
		if unicode.IsDigit(r) {
			unicodeDigits++
		}
	}
	asciiBlocked := !hasASCIILetter && asciiDigits >= 10 && asciiDigits <= 14
	unicodeBlocked := !hasUnicodeLetter && unicodeDigits >= 10 && unicodeDigits <= 14
	return !asciiBlocked && !unicodeBlocked
}

func categoryAuditState(item Category) map[string]any {
	return map[string]any{
		"id":             item.ID,
		"company_id":     item.CompanyID,
		"label":          item.Name,
		"origin":         item.origin,
		"direction_hint": item.DirectionHint,
		"status":         item.Status,
		"display_order":  item.DisplayOrder,
		"version":        item.Version,
	}
}

func auditCategory(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, action string, before *Category, after Category) error {
	var beforeState map[string]any
	if before != nil {
		beforeState = categoryAuditState(*before)
	}
	detail, err := json.Marshal(map[string]any{
		"tenant_id":   tenant,
		"category_id": after.ID,
		"before":      beforeState,
		"after":       categoryAuditState(after),
	})
	if err != nil {
		return err
	}
	_, err = audit.AppendTx(ctx, tx, audit.Entry{Action: "finance.category." + action, ResourceType: "finance.category", ResourceID: after.ID, Outcome: audit.OutcomeSuccess, Detail: detail, RetentionUntil: time.Now().UTC().Add(financeAuditRetention)})
	return err
}
