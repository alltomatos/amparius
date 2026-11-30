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

var ErrInvalidNavMode = errors.New("nav_mode inválido")

// UIPreference é a preferência de navegação do usuário autenticado, sempre
// autoritativa no servidor (nunca só localStorage, requisito 5 do desenho).
type UIPreference struct {
	NavMode   string
	UpdatedAt time.Time
}

// GetUIPreference devolve a preferência do usuário autenticado no tenant do
// contexto, ou o padrão (top) quando o usuário nunca salvou uma preferência.
func (r *Repository) GetUIPreference(ctx context.Context, userID uuid.UUID) (UIPreference, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return UIPreference{}, err
	}
	var pref UIPreference
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT nav_mode, updated_at
			  FROM identity.ui_preference
			 WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID).
			Scan(&pref.NavMode, &pref.UpdatedAt)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return UIPreference{NavMode: NavModeTop}, nil
	}
	if err != nil {
		return UIPreference{}, fmt.Errorf("consultar preferência de navegação: %w", err)
	}
	return pref, nil
}

// PutUIPreference grava (upsert) a preferência do usuário autenticado no
// tenant do contexto. navMode fora dos valores aceitos é rejeitado antes de
// tocar o banco (ErrInvalidNavMode), mesma validação do CHECK da migration.
func (r *Repository) PutUIPreference(ctx context.Context, userID uuid.UUID, navMode string) (UIPreference, error) {
	if navMode != NavModeTop && navMode != NavModeSidebar {
		return UIPreference{}, ErrInvalidNavMode
	}
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return UIPreference{}, err
	}
	var pref UIPreference
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO identity.ui_preference (tenant_id, user_id, nav_mode, updated_at)
			VALUES ($1, $2, $3, now())
			ON CONFLICT (tenant_id, user_id)
			DO UPDATE SET nav_mode = EXCLUDED.nav_mode, updated_at = EXCLUDED.updated_at
			RETURNING nav_mode, updated_at`, tenantID, userID, navMode).
			Scan(&pref.NavMode, &pref.UpdatedAt)
	})
	if err != nil {
		return UIPreference{}, fmt.Errorf("salvar preferência de navegação: %w", err)
	}
	return pref, nil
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
		{Pattern: "GET /v1/users/me/ui-preference", Handler: h.available(h.get)},
		{Pattern: "PUT /v1/users/me/ui-preference", Handler: h.available(h.put)},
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
	principal, err := platformauth.PrincipalFromContext(r.Context())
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
	NavMode string `json:"navMode"`
}

func (h uiPreferenceHandler) put(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		writeAuthProductionError(w, r, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "método não permitido")
		return
	}
	principal, err := platformauth.PrincipalFromContext(r.Context())
	if err != nil {
		writeAuthProductionError(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "autenticação necessária")
		return
	}
	request, err := decodeAuthBody[putUIPreferenceRequest](w, r)
	if err != nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	pref, err := h.repository.PutUIPreference(r.Context(), principal.UserID, request.NavMode)
	if errors.Is(err, ErrInvalidNavMode) {
		writeAuthJSON(w, http.StatusBadRequest, map[string]any{
			"code": "VALIDATION_ERROR", "message": "navMode inválido",
			"details": map[string]any{"field": "navMode"},
			"traceId": observability.TraceIDFromContext(r.Context()),
		})
		return
	}
	if err != nil {
		writeAuthProductionError(w, r, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identidade indisponível")
		return
	}
	writeAuthJSON(w, http.StatusOK, uiPreferenceResponse(pref))
}

func uiPreferenceResponse(pref UIPreference) map[string]any {
	updatedAt := any(nil)
	if !pref.UpdatedAt.IsZero() {
		updatedAt = pref.UpdatedAt.UTC().Format(time.RFC3339Nano)
	}
	return map[string]any{"navMode": pref.NavMode, "updatedAt": updatedAt}
}
