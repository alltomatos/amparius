package finance

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/alltomatos/amparius/internal/platform/audit"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var errCashTolerancePermission = errors.New("permissão para configurar tolerância ausente")
var errCashToleranceOverlap = errors.New("vigência de tolerância sobreposta")

const tolerancesColumns = `id,scope,company_id,point_id,(amount*100)::bigint,to_char(valid_from,'YYYY-MM-DD'),to_char(valid_to,'YYYY-MM-DD'),version`
const toleranceAction = "configure_cash_tolerance"

type CashTolerance struct {
	ID          uuid.UUID  `json:"id"`
	Scope       string     `json:"scope"`
	CompanyID   *uuid.UUID `json:"company_id"`
	PointID     *uuid.UUID `json:"point_id"`
	AmountCents int64      `json:"amount_cents"`
	ValidFrom   string     `json:"valid_from"`
	ValidTo     *string    `json:"valid_to"`
	Version     int        `json:"version"`
}

type cashToleranceInput struct {
	Scope     string          `json:"scope"`
	CompanyID *uuid.UUID      `json:"company_id"`
	PointID   *uuid.UUID      `json:"point_id"`
	Amount    json.RawMessage `json:"amount_cents"`
	ValidFrom *string         `json:"valid_from"`
	ValidTo   *string         `json:"valid_to"`
}

type cashTolerancePatch struct {
	ValidTo         json.RawMessage `json:"valid_to"`
	ExpectedVersion int             `json:"expected_version"`
}

type cashToleranceEffective struct {
	AmountCents int64  `json:"amount_cents"`
	Level       string `json:"level"`
}

type cashToleranceList struct {
	Items     []CashTolerance         `json:"items"`
	Effective *cashToleranceEffective `json:"effective"`
}

type cashTolerancePermissions interface {
	HasEffectivePermissionAnywhere(context.Context, uuid.UUID, uuid.UUID, string, string) (bool, error)
	ResolveEffectivePermission(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, string) (auth.EffectivePermission, error)
}

func (r *Repository) tolerancePermission(ctx context.Context, tenant, company uuid.UUID, action string, anywhere bool) error {
	principal, err := auth.PrincipalFromContext(ctx)
	if err != nil || principal.TenantID != tenant {
		return errCashTolerancePermission
	}
	perms, ok := r.costCenterAccess.(cashTolerancePermissions)
	if !ok {
		return ErrFinanceScopeUnavailable
	}
	if anywhere {
		allowed, err := perms.HasEffectivePermissionAnywhere(ctx, tenant, principal.UserID, "finance", action)
		if err != nil {
			return err
		}
		if !allowed {
			return errCashTolerancePermission
		}
		return nil
	}
	grant, err := perms.ResolveEffectivePermission(ctx, tenant, principal.UserID, company, "finance", action)
	if err != nil {
		return err
	}
	if !grant.Allowed || grant.RecordScope != auth.RecordScopeAll {
		return errCashTolerancePermission
	}
	return nil
}

func (r *Repository) toleranceCompanyVisible(ctx context.Context, tenant, company uuid.UUID) error {
	if err := requireFinanceVisibility(ctx, company); err != nil {
		return err
	}
	if r.costCenterAccess == nil {
		return ErrFinanceScopeUnavailable
	}
	visible, err := r.costCenterAccess.CompanyBelongsToTenant(ctx, tenant, company)
	if err != nil {
		return err
	}
	if !visible {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) toleranceTarget(ctx context.Context, tenant uuid.UUID, input cashToleranceInput, write bool) (*uuid.UUID, error) {
	tenantWide := input.CompanyID == nil && input.PointID == nil
	if write {
		if err := r.tolerancePermission(ctx, tenant, uuid.Nil, toleranceAction, !tenantWide); err != nil {
			return nil, err
		}
	}
	if !tenantWide && !r.cashToleranceGranularEnabled {
		return nil, ErrNotFound
	}
	if input.CompanyID != nil {
		if *input.CompanyID == uuid.Nil {
			return nil, ErrInvalidHTTPFinanceRequest
		}
		if err := r.toleranceCompanyVisible(ctx, tenant, *input.CompanyID); err != nil {
			return nil, err
		}
	}
	target := input.CompanyID
	if input.PointID != nil {
		if *input.PointID == uuid.Nil {
			return nil, ErrInvalidHTTPFinanceRequest
		}
		err := r.database.WithTenantReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			target, err = requireCashPointScope(ctx, tx, tenant, *input.PointID)
			return err
		})
		if err != nil {
			return nil, err
		}
		if target != nil && (input.CompanyID == nil || *target != *input.CompanyID) {
			if err := r.toleranceCompanyVisible(ctx, tenant, *target); err != nil {
				return nil, err
			}
		}
	}
	if !write && input.CompanyID != nil && (target == nil || *input.CompanyID != *target) {
		if err := r.tolerancePermission(ctx, tenant, *input.CompanyID, "read", false); err != nil {
			if errors.Is(err, errCashTolerancePermission) {
				return nil, ErrNotFound
			}
			return nil, err
		}
	}

	action := "read"
	if write {
		action = toleranceAction
	}
	if !tenantWide {
		// Em legado, a configuração específica continua sujeita ao grant tenant-wide.
		id := uuid.Nil
		if target != nil {
			id = *target
		}
		if err := r.tolerancePermission(ctx, tenant, id, action, false); err != nil {
			if !write && errors.Is(err, errCashTolerancePermission) {
				return nil, ErrNotFound
			}
			return nil, err
		}
		if target == nil {
			return nil, ErrCashPointCompanyRequired
		}
		if input.CompanyID != nil && *input.CompanyID != *target {
			return nil, financeCompanyMismatch{companyID: *target}
		}
	}
	return target, nil
}

func (item *CashTolerance) scan(row pgx.Row) error {
	err := row.Scan(&item.ID, &item.Scope, &item.CompanyID, &item.PointID, &item.AmountCents, &item.ValidFrom, &item.ValidTo, &item.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func toleranceWriteError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23P01" && pgErr.ConstraintName == "cash_tolerance_no_overlap" {
		return errCashToleranceOverlap
	}
	return err
}

func auditCashTolerance(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, item CashTolerance, action string, before *string) error {
	principal, err := auth.PrincipalFromContext(ctx)
	if err != nil {
		return err
	}
	detail := map[string]any{"tenant_id": tenant, "actor_user_id": principal.UserID, "cash_tolerance_id": item.ID,
		"scope": item.Scope, "company_id": item.CompanyID, "point_id": item.PointID, "amount_cents": item.AmountCents, "valid_from": item.ValidFrom, "valid_to": item.ValidTo}
	if action == "ended" {
		detail["previous_valid_to"] = before
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = audit.AppendTx(ctx, tx, audit.Entry{Action: "finance.cash_tolerance." + action, ResourceType: "finance.cash_tolerance",
		ResourceID: item.ID, Outcome: audit.OutcomeSuccess, Detail: raw, RetentionUntil: time.Now().UTC().Add(financeAuditRetention)})
	return err
}

func (r *Repository) CreateCashTolerance(ctx context.Context, input cashToleranceInput) (CashTolerance, error) {
	tenant, err := db.TenantFromContext(ctx)
	if err != nil {
		return CashTolerance{}, err
	}
	if _, err = resolvedFinanceScope(ctx); err != nil {
		return CashTolerance{}, err
	}
	company, err := r.toleranceTarget(ctx, tenant, input, true)
	if err != nil {
		return CashTolerance{}, err
	}
	if !validToleranceScope(input.Scope, input.PointID) {
		return CashTolerance{}, ErrInvalidHTTPFinanceRequest
	}
	amount, err := financeAmount(input.Amount, false)
	if err != nil {
		return CashTolerance{}, err
	}
	from, err := financeDate("valid_from", input.ValidFrom, true)
	if err != nil || from.Year() < 1 {
		return CashTolerance{}, ErrInvalidHTTPFinanceRequest
	}
	var to *string
	if input.ValidTo != nil {
		date, err := financeDate("valid_to", input.ValidTo, true)
		if err != nil || date.Before(from) {
			return CashTolerance{}, ErrInvalidHTTPFinanceRequest
		}
		value := date.Format(time.DateOnly)
		to = &value
	}
	var item CashTolerance
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		err := item.scan(tx.QueryRow(ctx, `INSERT INTO finance.cash_tolerance(tenant_id,scope,company_id,point_id,amount,valid_from,valid_to)
   VALUES($1,$2,$3,$4,$5::numeric/100,$6::text::date,$7::text::date) RETURNING `+tolerancesColumns,
			tenant, input.Scope, company, input.PointID, amount, from.Format(time.DateOnly), to))
		if err != nil {
			return toleranceWriteError(err)
		}
		return auditCashTolerance(ctx, tx, tenant, item, "created", nil)
	})
	return item, err
}

func validToleranceScope(scope string, point *uuid.UUID) bool {
	return scope == "session" || scope == "batch" && point == nil
}

func (r *Repository) EndCashTolerance(ctx context.Context, id uuid.UUID, input cashTolerancePatch) (CashTolerance, error) {
	tenant, err := db.TenantFromContext(ctx)
	if err != nil {
		return CashTolerance{}, err
	}
	if _, err = resolvedFinanceScope(ctx); err != nil {
		return CashTolerance{}, err
	}
	if err := r.tolerancePermission(ctx, tenant, uuid.Nil, toleranceAction, true); err != nil {
		return CashTolerance{}, err
	}
	var item CashTolerance
	err = r.database.WithTenantReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return item.scan(tx.QueryRow(ctx, "SELECT "+tolerancesColumns+" FROM finance.cash_tolerance WHERE tenant_id=$1 AND id=$2", tenant, id))
	})
	if err != nil {
		return CashTolerance{}, err
	}
	if _, err = r.toleranceTarget(ctx, tenant, cashToleranceInput{CompanyID: item.CompanyID, PointID: item.PointID}, true); err != nil {
		return CashTolerance{}, err
	}
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := item.scan(tx.QueryRow(ctx, "SELECT "+tolerancesColumns+" FROM finance.cash_tolerance WHERE tenant_id=$1 AND id=$2 FOR UPDATE", tenant, id)); err != nil {
			return err
		}
		if input.ExpectedVersion <= 0 {
			return ErrInvalidHTTPFinanceRequest
		}
		var requested *string
		decodeErr := json.Unmarshal(input.ValidTo, &requested)
		if len(input.ValidTo) != 0 && decodeErr == nil && (requested == nil && item.ValidTo == nil || requested != nil && item.ValidTo != nil && *requested == *item.ValidTo) {
			return nil
		}
		if item.Version != input.ExpectedVersion {
			return ErrVersionConflict
		}
		if len(input.ValidTo) == 0 {
			return nil
		}
		date, err := financeDate("valid_to", requested, true)
		if decodeErr != nil || err != nil {
			return ErrInvalidHTTPFinanceRequest
		}
		value := date.Format(time.DateOnly)
		if value < item.ValidFrom || item.ValidTo != nil && value > *item.ValidTo {
			return ErrInvalidHTTPFinanceRequest
		}
		before := item.ValidTo
		if err := item.scan(tx.QueryRow(ctx, `UPDATE finance.cash_tolerance SET valid_to=$3::text::date,version=version+1,updated_at=statement_timestamp()
   WHERE tenant_id=$1 AND id=$2 RETURNING `+tolerancesColumns, tenant, id, value)); err != nil {
			return toleranceWriteError(err)
		}
		return auditCashTolerance(ctx, tx, tenant, item, "ended", before)
	})
	return item, err
}

func (r *Repository) ListCashTolerances(ctx context.Context, filter cashToleranceInput, day *string) (cashToleranceList, error) {
	tenant, err := db.TenantFromContext(ctx)
	if err != nil {
		return cashToleranceList{}, err
	}
	companyIDs, err := financeScopeFilter(ctx)
	if err != nil {
		return cashToleranceList{}, err
	}
	if filter.Scope == "" && (filter.CompanyID != nil || filter.PointID != nil || day != nil) || filter.Scope != "" && !validToleranceScope(filter.Scope, filter.PointID) {
		return cashToleranceList{}, ErrInvalidHTTPFinanceRequest
	}
	if filter.CompanyID == nil && filter.PointID == nil {
		if err := r.tolerancePermission(ctx, tenant, uuid.Nil, "read", true); err != nil {
			return cashToleranceList{}, err
		}
	}
	company, err := r.toleranceTarget(ctx, tenant, filter, false)
	if err != nil {
		return cashToleranceList{}, err
	}
	at := time.Now()
	if day != nil {
		civil, err := financeDate("on_date", day, true)
		if err != nil || civil.Year() < 1 {
			return cashToleranceList{}, ErrInvalidHTTPFinanceRequest
		}
		at = civil.Add(12 * time.Hour)
	}
	result := cashToleranceList{Items: []CashTolerance{}}
	err = r.database.WithTenantReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT "+tolerancesColumns+` FROM finance.cash_tolerance
   WHERE tenant_id=$1 AND ($2='' OR scope=$2)
   AND ($3::uuid IS NULL OR company_id=$3) AND ($4::uuid IS NULL OR point_id=$4)
   AND ($5::uuid[] IS NULL OR company_id IS NULL OR company_id=ANY($5))
   AND ($6 OR company_id IS NULL)
   AND valid_from<=($7::timestamptz AT TIME ZONE 'America/Sao_Paulo')::date
   AND (valid_to IS NULL OR valid_to>=($7::timestamptz AT TIME ZONE 'America/Sao_Paulo')::date)
   ORDER BY scope,company_id,point_id,valid_from DESC,id`, tenant, filter.Scope, company, filter.PointID, companyIDs, r.cashToleranceGranularEnabled, at)
		if err != nil {
			return err
		}
		for rows.Next() {
			var item CashTolerance
			if err := item.scan(rows); err != nil {
				rows.Close()
				return err
			}
			result.Items = append(result.Items, item)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if filter.Scope != "" {
			cents, level, err := resolveCashToleranceCents(ctx, tx, tenant, filter.Scope, at, toleranceID(company), toleranceID(filter.PointID), r.cashToleranceGranularEnabled)
			if err != nil {
				return err
			}
			result.Effective = &cashToleranceEffective{AmountCents: cents, Level: level}
		}
		return nil
	})
	if err != nil {
		return cashToleranceList{}, err
	}
	if company == nil {
		permissions := make(map[uuid.UUID]bool)
		visible := result.Items[:0]
		for _, item := range result.Items {
			if item.CompanyID != nil {
				id := *item.CompanyID
				allowed, checked := permissions[id]
				if !checked {
					err := r.tolerancePermission(ctx, tenant, id, "read", false)
					if err != nil && !errors.Is(err, errCashTolerancePermission) {
						return cashToleranceList{}, err
					}
					allowed = err == nil
					permissions[id] = allowed
				}
				if !allowed {
					continue
				}
			}
			visible = append(visible, item)
		}
		result.Items = visible
	}
	return result, nil
}

func toleranceID(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}

func (h productionHandler) createCashTolerance(w http.ResponseWriter, r *http.Request) {
	input, err := decodeFinanceBody[cashToleranceInput](w, r)
	if err != nil {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	item, err := h.service.CreateCashTolerance(r.Context(), input)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusCreated, item)
}

func (h productionHandler) endCashTolerance(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	input, bodyErr := decodeFinanceBody[cashTolerancePatch](w, r)
	if err != nil || id == uuid.Nil || bodyErr != nil {
		writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
		return
	}
	item, err := h.service.EndCashTolerance(r.Context(), id, input)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, item)
}

func (h productionHandler) listCashTolerances(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	filter := cashToleranceInput{Scope: query.Get("scope")}
	for name, target := range map[string]**uuid.UUID{"point_id": &filter.PointID, "company_id": &filter.CompanyID} {
		if query.Has(name) {
			id, err := uuid.Parse(query.Get(name))
			if err != nil || id == uuid.Nil {
				writeFinanceProductionServiceError(w, r, ErrInvalidHTTPFinanceRequest)
				return
			}
			*target = &id
		}
	}
	var day *string
	if query.Has("on_date") {
		value := query.Get("on_date")
		day = &value
	}
	result, err := h.service.ListCashTolerances(r.Context(), filter, day)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, result)
}
