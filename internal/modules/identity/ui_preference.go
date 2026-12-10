package identity

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/alltomatos/amparius/internal/platform/observability"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// NavModeTop e NavModeSidebar são os únicos valores aceitos para nav_mode
// (desenho CW-04, docs/design/ux-navegacao-modulos-client-web.md §8).
const (
	NavModeTop     = "top"
	NavModeSidebar = "sidebar"
)

// Locales suportados para a interface (ADR 0049 §1, docs/contracts/i18n-v1.md).
// pt-BR é o padrão e o fallback final; moeda e fiscal não derivam do locale.
const (
	LocalePtBR  = "pt-BR"
	LocalePtPT  = "pt-PT"
	LocaleEs419 = "es-419"
)

var (
	ErrInvalidNavMode     = errors.New("nav_mode inválido")
	ErrInvalidLocale      = errors.New("locale inválido")
	ErrEmptyUIPreference  = errors.New("informe navMode e/ou locale")
	ErrUIPreferenceNoUser = errors.New("usuário do contexto não encontrado")
)

// UIPreference é a preferência de interface do usuário autenticado, sempre
// autoritativa no servidor (nunca só localStorage, requisito 5 do desenho).
// Locale vem de identity.app_user (I18N-01B.1); navMode de
// identity.ui_preference.
type UIPreference struct {
	NavMode   string
	Locale    string
	UpdatedAt time.Time
}

// GetUIPreference devolve a preferência do usuário autenticado no tenant do
// contexto, ou os padrões (navMode top, locale pt-BR) quando o usuário nunca
// salvou uma preferência de navegação.
func (r *Repository) GetUIPreference(ctx context.Context, userID uuid.UUID) (UIPreference, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return UIPreference{}, err
	}
	var pref UIPreference
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return scanUIPreference(ctx, tx, tenantID, userID, &pref)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return UIPreference{NavMode: NavModeTop, Locale: LocalePtBR}, nil
	}
	if err != nil {
		return UIPreference{}, fmt.Errorf("consultar preferência de interface: %w", err)
	}
	return pref, nil
}

// PutUIPreference grava (upsert) só a preferência de navegação, preservando a
// assinatura usada pelos chamadores existentes.
func (r *Repository) PutUIPreference(ctx context.Context, userID uuid.UUID, navMode string) (UIPreference, error) {
	return r.PutUIPreferenceFields(ctx, userID, &navMode, nil)
}

// PutUIPreferenceFields grava atualização parcial: navMode e/ou locale. Campo
// nil não é tocado; ambos nil é rejeitado antes de abrir transação. Valores
// fora das listas aceitas são rejeitados antes de tocar o banco, mesma
// validação dos CHECKs das migrations.
func (r *Repository) PutUIPreferenceFields(ctx context.Context, userID uuid.UUID, navMode, locale *string) (UIPreference, error) {
	if navMode == nil && locale == nil {
		return UIPreference{}, ErrEmptyUIPreference
	}
	if navMode != nil && *navMode != NavModeTop && *navMode != NavModeSidebar {
		return UIPreference{}, ErrInvalidNavMode
	}
	if locale != nil && !ValidLocale(*locale) {
		return UIPreference{}, ErrInvalidLocale
	}
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return UIPreference{}, err
	}
	var pref UIPreference
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if navMode != nil {
			if _, err := tx.Exec(ctx, `
				INSERT INTO identity.ui_preference (tenant_id, user_id, nav_mode, updated_at)
				VALUES ($1, $2, $3, now())
				ON CONFLICT (tenant_id, user_id)
				DO UPDATE SET nav_mode = EXCLUDED.nav_mode, updated_at = EXCLUDED.updated_at`,
				tenantID, userID, *navMode); err != nil {
				return err
			}
		}
		if locale != nil {
			tag, err := tx.Exec(ctx, `
				UPDATE identity.app_user
				   SET locale = $3
				 WHERE tenant_id = $1 AND id = $2`, tenantID, userID, *locale)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrUIPreferenceNoUser
			}
		}
		return scanUIPreference(ctx, tx, tenantID, userID, &pref)
	})
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, ErrUIPreferenceNoUser) {
		return UIPreference{}, ErrUIPreferenceNoUser
	}
	if err != nil {
		return UIPreference{}, fmt.Errorf("salvar preferência de interface: %w", err)
	}
	return pref, nil
}

// ValidLocale informa se o valor está na lista fechada de locales da
// interface (ADR 0049 §1). Locale nunca é aceito como texto livre.
func ValidLocale(value string) bool {
	switch value {
	case LocalePtBR, LocalePtPT, LocaleEs419:
		return true
	default:
		return false
	}
}

// scanUIPreference lê navMode (com padrão top), locale e updated_at numa única
// consulta, sempre escopada por tenant + usuário do contexto.
func scanUIPreference(ctx context.Context, tx pgx.Tx, tenantID, userID uuid.UUID, pref *UIPreference) error {
	var updatedAt *time.Time
	err := tx.QueryRow(ctx, `
		SELECT COALESCE(p.nav_mode, $3), u.locale, p.updated_at
		  FROM identity.app_user u
		  LEFT JOIN identity.ui_preference p
		    ON p.tenant_id = u.tenant_id AND p.user_id = u.id
		 WHERE u.tenant_id = $1 AND u.id = $2`, tenantID, userID, NavModeTop).
		Scan(&pref.NavMode, &pref.Locale, &updatedAt)
	if err != nil {
		return err
	}
	if updatedAt != nil {
		pref.UpdatedAt = *updatedAt
	}
	return nil
}

type uiPreferenceHandler struct {
	repository *Repository
}

// SelfServiceUIPreferenceRoutes monta GET/PUT /v1/users/me/ui-preference,
// protegidas só por autenticação (sem Permission de negócio): é um dado
// pessoal do usuário, não uma capacidade de módulo — qualquer papel
// autenticado lê/grava a própria preferência (AUTH-01D §10.1).
func SelfServiceUIPreferenceRoutes(repository *Repository) []httpserver.AuthenticatedRoute {
	h := uiPreferenceHandler{repository: repository}
	return []httpserver.AuthenticatedRoute{
		{Pattern: "GET /v1/users/me/ui-preference", Handler: h.available(h.get), AllowWithoutCompany: true},
		{Pattern: "PUT /v1/users/me/ui-preference", Handler: h.available(h.put), AllowWithoutCompany: true},
	}
}

func (h uiPreferenceHandler) available(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if h.repository == nil {
			writeAuthProductionError(w, r, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identidade indisponível")
			return
		}
		next(w, r)
	})
}

func (h uiPreferenceHandler) get(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAuthProductionError(w, r, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "método não permitido")
		return
	}
	principal, err := platformauth.PrincipalFromContextAllowRestricted(r.Context())
	if err != nil {
		writeAuthProductionError(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "autenticação necessária")
		return
	}
	pref, err := h.repository.GetUIPreference(r.Context(), principal.UserID)
	if err != nil {
		writeAuthProductionError(w, r, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identidade indisponível")
		return
	}
	writeAuthJSON(w, http.StatusOK, uiPreferenceResponse(pref))
}

type putUIPreferenceRequest struct {
	NavMode *string `json:"navMode"`
	Locale  *string `json:"locale"`
}

func (h uiPreferenceHandler) put(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		writeAuthProductionError(w, r, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "método não permitido")
		return
	}
	principal, err := platformauth.PrincipalFromContextAllowRestricted(r.Context())
	if err != nil {
		writeAuthProductionError(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "autenticação necessária")
		return
	}
	request, err := decodeAuthBody[putUIPreferenceRequest](w, r)
	if err != nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	if request.NavMode == nil && request.Locale == nil {
		writeUIPreferenceValidationError(w, r, "informe navMode e/ou locale", "")
		return
	}
	pref, err := h.repository.PutUIPreferenceFields(r.Context(), principal.UserID, request.NavMode, request.Locale)
	if errors.Is(err, ErrInvalidNavMode) {
		writeUIPreferenceValidationError(w, r, "navMode inválido", "navMode")
		return
	}
	if errors.Is(err, ErrInvalidLocale) {
		writeUIPreferenceValidationError(w, r, "locale inválido", "locale")
		return
	}
	if errors.Is(err, ErrEmptyUIPreference) {
		writeUIPreferenceValidationError(w, r, "informe navMode e/ou locale", "")
		return
	}
	if err != nil {
		writeAuthProductionError(w, r, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identidade indisponível")
		return
	}
	writeAuthJSON(w, http.StatusOK, uiPreferenceResponse(pref))
}

func writeUIPreferenceValidationError(w http.ResponseWriter, r *http.Request, message, field string) {
	details := map[string]any{}
	if field != "" {
		details["field"] = field
	}
	writeAuthJSON(w, http.StatusBadRequest, map[string]any{
		"code": "VALIDATION_ERROR", "message": message,
		"details": details,
		"traceId": observability.TraceIDFromContext(r.Context()),
	})
}

func uiPreferenceResponse(pref UIPreference) map[string]any {
	updatedAt := any(nil)
	if !pref.UpdatedAt.IsZero() {
		updatedAt = pref.UpdatedAt.UTC().Format(time.RFC3339Nano)
	}
	return map[string]any{"navMode": pref.NavMode, "locale": pref.Locale, "updatedAt": updatedAt}
}
