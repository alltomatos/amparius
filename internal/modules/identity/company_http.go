package identity

import (
	"errors"
	"net/http"

	"github.com/alltomatos/amparius/internal/modules/party"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
)

// Contrato identity-company-v1 (issue #260, FIN-UI-00): cadastro da matriz e
// das filiais do tenant. Estas rotas nunca passam por RequireTenantCompany —
// são o único caminho para sair do estado "sem empresa".
//
//   GET  /v1/identity/company                                      identity:read
//   POST /v1/identity/companies                                    identity:write
//   POST /v1/identity/companies/{companyId}/establishments         identity:write

type companyHandler struct {
	repository *Repository
}

// CompanyRoutes monta as rotas de cadastro de empresa/filial.
func CompanyRoutes(repository *Repository) []httpserver.AuthenticatedRoute {
	h := companyHandler{repository: repository}
	return []httpserver.AuthenticatedRoute{
		{Pattern: "GET /v1/identity/company", Permission: platformauth.PermissionIdentityRead, Handler: h.available(h.getStatus)},
		{Pattern: "POST /v1/identity/companies", Permission: platformauth.PermissionIdentityWrite, Handler: h.available(h.registerCompany)},
		{Pattern: "POST /v1/identity/companies/{companyId}/establishments", Permission: platformauth.PermissionIdentityWrite, Handler: h.available(h.registerBranch)},
	}
}

func (h companyHandler) available(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if h.repository == nil {
			writeAuthProductionError(w, r, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identidade indisponível")
			return
		}
		next(w, r)
	})
}

// getStatus devolve se o tenant já tem empresa — usada pela tela para
// decidir se roteia para Configurações > Empresa (issue #260, regra 1).
func (h companyHandler) getStatus(w http.ResponseWriter, r *http.Request) {
	hasCompany, err := h.repository.TenantHasCompany(r.Context())
	if err != nil {
		writeCompanyAdminError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusOK, map[string]any{"hasCompany": hasCompany})
}

type registerCompanyRequest struct {
	Document              string `json:"document"`
	Name                  string `json:"name"`
	Kind                  string `json:"kind"`
	EstablishmentDocument string `json:"establishmentDocument"`
	EstablishmentName     string `json:"establishmentName"`
	Street                string `json:"street"`
	Number                string `json:"number"`
	City                  string `json:"city"`
	State                 string `json:"state"`
	Zip                   string `json:"zip"`
}

func (h companyHandler) registerCompany(w http.ResponseWriter, r *http.Request) {
	key, ok := requireIdempotencyKeyValue(w, r)
	if !ok {
		return
	}
	request, err := decodeAuthBody[registerCompanyRequest](w, r)
	if err != nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	result, err := h.repository.RegisterCompany(r.Context(), key, RegisterCompanyInput{
		Document:              request.Document,
		Name:                  request.Name,
		Kind:                  request.Kind,
		EstablishmentDocument: request.EstablishmentDocument,
		EstablishmentName:     request.EstablishmentName,
		Street:                request.Street,
		Number:                request.Number,
		City:                  request.City,
		State:                 request.State,
		Zip:                   request.Zip,
	})
	if err != nil {
		writeCompanyAdminError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusCreated, map[string]any{
		"companyId":       result.CompanyID,
		"establishmentId": result.EstablishmentID,
	})
}

type registerBranchRequest struct {
	Document string `json:"document"`
	Name     string `json:"name"`
	Street   string `json:"street"`
	Number   string `json:"number"`
	City     string `json:"city"`
	State    string `json:"state"`
	Zip      string `json:"zip"`
}

func (h companyHandler) registerBranch(w http.ResponseWriter, r *http.Request) {
	companyID, err := uuid.Parse(r.PathValue("companyId"))
	if err != nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "companyId inválido")
		return
	}
	key, ok := requireIdempotencyKeyValue(w, r)
	if !ok {
		return
	}
	request, err := decodeAuthBody[registerBranchRequest](w, r)
	if err != nil {
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "corpo inválido")
		return
	}
	establishmentID, err := h.repository.RegisterBranch(r.Context(), key, RegisterBranchInput{
		CompanyID: companyID,
		Document:  request.Document,
		Name:      request.Name,
		Street:    request.Street,
		Number:    request.Number,
		City:      request.City,
		State:     request.State,
		Zip:       request.Zip,
	})
	if err != nil {
		writeCompanyAdminError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusCreated, map[string]any{"establishmentId": establishmentID})
}

func writeCompanyAdminError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrInvalidCompanyRequest), errors.Is(err, party.ErrInvalidCNPJ):
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, ErrCompanyAlreadyRegistered):
		writeAuthProductionError(w, r, http.StatusConflict, "COMPANY_ALREADY_REGISTERED", "o tenant já tem empresa cadastrada")
	case errors.Is(err, ErrEstablishmentCompanyNotFound):
		writeAuthProductionError(w, r, http.StatusNotFound, "COMPANY_NOT_FOUND", "empresa não encontrada no tenant")
	case errors.Is(err, ErrGroupIdempotencyConflict):
		writeAuthProductionError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "a mesma Idempotency-Key foi usada com outro corpo")
	default:
		writeAuthProductionError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "falha ao processar cadastro de empresa")
	}
}
