package identity

import (
	"context"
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
//   GET  /v1/identity/company                                      identity.company:read (sem Idempotency-Key)
//   POST /v1/identity/companies                                    identity.company:write
//   POST /v1/identity/companies/{companyId}/establishments         identity.company:write, restrito à empresa do caminho

// companyTargetAuthorizer é implementado opcionalmente pelo Gate real
// (*platformauth.Service). Permite checar a permissão contra uma empresa
// específica do caminho (companyId), em vez da empresa da sessão —
// corrige o achado do parecer #260-A ("a permissão da rota é resolvida no
// CNPJ da sessão, sem prova de autorização sobre a empresa-alvo"). Um double
// de teste sem este método cai no Gate.Allows estático, preservando testes
// existentes que não montam um *platformauth.Service completo.
type companyTargetAuthorizer interface {
	AllowsEffectiveForCompany(ctx context.Context, principal platformauth.Principal, permission platformauth.Permission, targetCompanyID uuid.UUID) (platformauth.EffectivePermission, error)
}

type companyHandler struct {
	repository *Repository
	gate       platformauth.Gate
}

// CompanyRoutes monta as rotas de cadastro de empresa/filial. gate é usado
// apenas para a checagem adicional de permissão restrita à empresa-alvo na
// rota de filial; pode ser nil em testes que não exercitam esse caminho.
func CompanyRoutes(repository *Repository, gate platformauth.Gate) []httpserver.AuthenticatedRoute {
	h := companyHandler{repository: repository, gate: gate}
	return []httpserver.AuthenticatedRoute{
		{Pattern: "GET /v1/identity/company", Permission: platformauth.PermissionIdentityCompanyRead, Handler: h.available(h.getStatus), AllowWithoutCompany: true},
		{Pattern: "POST /v1/identity/companies", Permission: platformauth.PermissionIdentityCompanyWrite, Handler: h.available(h.registerCompany), AllowWithoutCompany: true},
		{Pattern: "POST /v1/identity/companies/{companyId}/establishments", Permission: platformauth.PermissionIdentityCompanyWrite, Handler: h.available(h.registerBranch), AllowWithoutCompany: true},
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
	principal, err := platformauth.PrincipalFromContextAllowRestricted(r.Context())
	if err != nil {
		writeAuthProductionError(w, r, http.StatusForbidden, "SCOPE_FORBIDDEN", "escopo não autorizado")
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
		ActingUserID:          principal.UserID,
		Origin:                AuditOriginAPI,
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
	if !h.authorizedForCompany(r, companyID) {
		writeAuthProductionError(w, r, http.StatusForbidden, "PERMISSION_DENIED", "permissão insuficiente para esta empresa")
		return
	}
	principal, err := platformauth.PrincipalFromContextAllowRestricted(r.Context())
	if err != nil {
		writeAuthProductionError(w, r, http.StatusForbidden, "SCOPE_FORBIDDEN", "escopo não autorizado")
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
		CompanyID:    companyID,
		Document:     request.Document,
		Name:         request.Name,
		Street:       request.Street,
		Number:       request.Number,
		City:         request.City,
		State:        request.State,
		Zip:          request.Zip,
		ActingUserID: principal.UserID,
		Origin:       AuditOriginAPI,
	})
	if err != nil {
		writeCompanyAdminError(w, r, err)
		return
	}
	writeAuthJSON(w, http.StatusCreated, map[string]any{"establishmentId": establishmentID})
}

// authorizedForCompany reautoriza identity.company:write contra a empresa
// do caminho (companyId), não a empresa da sessão. #286: falha fechado — um
// Gate sem a checagem por empresa-alvo NÃO libera a rota (antes retornava
// true); a mesma permissão efetiva decide o acesso e a mensagem.
func (h companyHandler) authorizedForCompany(r *http.Request, companyID uuid.UUID) bool {
	authorizer, ok := h.gate.(companyTargetAuthorizer)
	if !ok {
		return false
	}
	principal, err := platformauth.PrincipalFromContextAllowRestricted(r.Context())
	if err != nil {
		return false
	}
	eff, err := authorizer.AllowsEffectiveForCompany(r.Context(), principal, platformauth.PermissionIdentityCompanyWrite, companyID)
	if err != nil {
		return false
	}
	return eff.Allowed
}

func writeCompanyAdminError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrInvalidCompanyRequest), errors.Is(err, party.ErrInvalidCNPJ):
		writeAuthProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, ErrCompanyAlreadyRegistered):
		writeAuthProductionError(w, r, http.StatusConflict, "COMPANY_ALREADY_REGISTERED", "o tenant já tem empresa cadastrada")
	case errors.Is(err, ErrEstablishmentCompanyNotFound):
		writeAuthProductionError(w, r, http.StatusNotFound, "COMPANY_NOT_FOUND", "empresa não encontrada no tenant")
	case errors.Is(err, ErrCompanyDocumentNotSanitized):
		writeAuthProductionError(w, r, http.StatusConflict, "COMPANY_DOCUMENT_NOT_SANITIZED", "empresa com documento inválido precisa de saneamento antes de cadastrar filial")
	case errors.Is(err, ErrCompanyWriteScopeUnsupported):
		writeAuthProductionError(w, r, http.StatusForbidden, "RECORD_SCOPE_UNSUPPORTED", "escopo de registro não suportado nesta versão")
	case errors.Is(err, ErrCompanyWriteDenied):
		writeAuthProductionError(w, r, http.StatusForbidden, "PERMISSION_DENIED", "permissão insuficiente para esta empresa")
	case errors.Is(err, ErrGroupIdempotencyConflict):
		writeAuthProductionError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "a mesma Idempotency-Key foi usada com outro corpo")
	default:
		writeAuthProductionError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "falha ao processar cadastro de empresa")
	}
}
