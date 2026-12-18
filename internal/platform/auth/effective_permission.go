package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// RecordScope é o alcance de uma permissão efetiva sobre registros: "all" lê/
// escreve qualquer registro do tenant (dentro da empresa, quando aplicável);
// "own" filtra pelo dono do registro (ADR 0056 §1/§3). "own" só vale quando
// nenhum grupo do usuário concede "all" para o mesmo módulo+ação+empresa —
// grupos apenas somam acesso, nunca restringem um ao outro.
const (
	RecordScopeAll = "all"
	RecordScopeOwn = "own"
)

// ErrGroupResolutionFailed é a falha de leitura dos grupos/permissões do
// usuário (banco indisponível, RLS inconsistente etc.). É deliberadamente
// distinto de ErrPermissionDenied: a ADR 0056 exige que esta falha bloqueie
// (fail-closed) com um código de erro diferente de "sem permissão", para que
// quem opera o sistema não confunda uma indisponibilidade com uma negação de
// acesso legítima.
var ErrGroupResolutionFailed = errors.New("falha ao resolver permissão efetiva de grupos")

// ErrRecordScopeUnsupported é a concessão (ou herança) de `record_scope =
// "own"` quando nenhum caminho de negócio filtra por dono do registro. Como
// conceder "own" sem filtro equivale a conceder "all" silenciosamente, o
// middleware recusa a requisição com 403 próprio (rework #146, fail-closed).
// A concessão em si já é recusada na API de administração; esta guarda cobre
// linha legada criada fora dela.
var ErrRecordScopeUnsupported = errors.New("record_scope \"own\" sem filtro por dono não é suportado nesta versão")

// EffectivePermission é o resultado de unir as permissões de todos os grupos
// do usuário para um módulo+ação+empresa. RecordScope só é significativo
// quando Allowed é true.
type EffectivePermission struct {
	Allowed     bool
	RecordScope string
}

// EffectiveGrant é uma permissão efetiva já resolvida, com a empresa em que
// vale (nil = todas as empresas do tenant) e o alcance de registro. É usada
// por quem precisa comparar conjuntos de permissões — a administração de
// acesso exige que o administrador só conceda o que ele próprio possui
// (ADR 0056 §2, rework RBAC-01B).
type EffectiveGrant struct {
	ModuleCode  string
	Action      string
	CompanyID   *uuid.UUID
	RecordScope string
}

// EffectivePermissionLister enumera as permissões efetivas de um usuário no
// tenant e na empresa do contexto. Implementado por internal/modules/identity
// sob RLS; qualquer erro de leitura é devolvido como erro (nunca como lista
// vazia silenciosa), para que o chamador bloqueie fail-closed.
type EffectivePermissionLister interface {
	ListEffectivePermissions(ctx context.Context, tenantID, userID, companyID uuid.UUID) ([]EffectiveGrant, error)
}

// EffectivePermissionResolver calcula a permissão efetiva (união dos grupos)
// de um usuário para módulo+ação, dentro do tenant e empresa do contexto
// autenticado. A implementação real consulta identity.user_group e
// identity.group_permission sob RLS (internal/modules/identity); qualquer
// erro de leitura deve ser devolvido como erro (nunca como Allowed=false),
// para que o chamador distinga "sem permissão" de "não consegui checar".
type EffectivePermissionResolver interface {
	ResolveEffectivePermission(ctx context.Context, tenantID, userID, companyID uuid.UUID, moduleCode, action string) (EffectivePermission, error)
}

// SetEffectivePermissions pluga o resolver de permissão efetiva por grupos
// (ADR 0056) no serviço de autenticação já existente (ADR 0024). É chamado
// uma única vez no bootstrap; sem ele, AllowsEffective cai no RolePolicy
// estático anterior (compatibilidade com código ainda não migrado para a
// fatia RBAC-01B).
func (s *Service) SetEffectivePermissions(resolver EffectivePermissionResolver) {
	if s == nil {
		return
	}
	s.permissions = resolver
}

// splitPermission decompõe uma Permission "modulo:acao" nas colunas que o
// schema de grupos usa. Permissões malformadas (sem ":") nunca casam com
// nenhuma linha de group_permission e portanto são negadas.
func splitPermission(permission Permission) (moduleCode, action string, ok bool) {
	parts := strings.SplitN(string(permission), ":", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// AllowsEffective decide module+ação para o principal autenticado, usando a
// permissão efetiva por grupos quando um resolver está configurado (ADR 0056)
// ou o RolePolicy estático anterior quando não está (ADR 0024, inalterado).
// Erro de leitura de grupo é devolvido como ErrGroupResolutionFailed: o
// chamador deve bloquear o acesso sem reportá-lo como PERMISSION_DENIED.
func (s *Service) AllowsEffective(ctx context.Context, principal Principal, permission Permission) (EffectivePermission, error) {
	if s == nil || !principal.MFAAuthenticated || principal.TenantID == uuid.Nil || principal.CompanyID == uuid.Nil || permission == "" {
		return EffectivePermission{}, nil
	}
	if s.permissions == nil {
		return EffectivePermission{Allowed: s.policy.Allows(principal.Roles, permission), RecordScope: RecordScopeAll}, nil
	}
	moduleCode, action, ok := splitPermission(permission)
	if !ok {
		return EffectivePermission{}, nil
	}
	eff, err := s.permissions.ResolveEffectivePermission(ctx, principal.TenantID, principal.UserID, principal.CompanyID, moduleCode, action)
	if err != nil {
		return EffectivePermission{}, fmt.Errorf("%w: %v", ErrGroupResolutionFailed, err)
	}
	if !eff.Allowed {
		return EffectivePermission{}, nil
	}
	// Fail-closed (rework #146): sem consumidor que filtre por dono do
	// registro, "own" no banco não pode virar acesso total na prática.
	if eff.RecordScope == RecordScopeOwn {
		return EffectivePermission{}, ErrRecordScopeUnsupported
	}
	return EffectivePermission{Allowed: true, RecordScope: RecordScopeAll}, nil
}

// AllowsEffectiveForCompany é AllowsEffective, mas resolve a permissão para
// uma empresa-alvo explícita em vez da empresa da sessão (principal.CompanyID).
// Usada por rotas que recebem o identificador da empresa no caminho — p.ex.
// cadastro de filial sob uma empresa específica (issue #260-A, parecer: "a
// permissão da rota é resolvida no CNPJ da sessão, sem prova de autorização
// sobre a empresa-alvo"). Um gestor com `identity.company:write` concedido
// apenas para a empresa A nunca autoriza uma escrita contra a empresa B,
// mesmo que A seja a empresa ativa da sessão.
func (s *Service) AllowsEffectiveForCompany(ctx context.Context, principal Principal, permission Permission, targetCompanyID uuid.UUID) (EffectivePermission, error) {
	if s == nil || !principal.MFAAuthenticated || principal.TenantID == uuid.Nil || targetCompanyID == uuid.Nil || permission == "" {
		return EffectivePermission{}, nil
	}
	if s.permissions == nil {
		return EffectivePermission{Allowed: s.policy.Allows(principal.Roles, permission), RecordScope: RecordScopeAll}, nil
	}
	moduleCode, action, ok := splitPermission(permission)
	if !ok {
		return EffectivePermission{}, nil
	}
	eff, err := s.permissions.ResolveEffectivePermission(ctx, principal.TenantID, principal.UserID, targetCompanyID, moduleCode, action)
	if err != nil {
		return EffectivePermission{}, fmt.Errorf("%w: %v", ErrGroupResolutionFailed, err)
	}
	if !eff.Allowed {
		return EffectivePermission{}, nil
	}
	if eff.RecordScope == RecordScopeOwn {
		return EffectivePermission{}, ErrRecordScopeUnsupported
	}
	return EffectivePermission{Allowed: true, RecordScope: RecordScopeAll}, nil
}

// TenantWideEffectiveGate é implementado por quem resolve permissões efetivas
// sem empresa (existente no tenant, não na empresa). Usado pela sessão
// restrita do estado "sem empresa" (#260-A2): só concessões globais
// (company_id NULL) valem.
type TenantWideEffectiveGate interface {
	AllowsEffectiveWithoutCompany(ctx context.Context, principal Principal, permission Permission) (EffectivePermission, error)
}

// AllowsEffectiveWithoutCompany resolve a permissão efetiva apenas com as
// concessões globais do tenant (company_id NULL), sem empresa na sessão.
func (s *Service) AllowsEffectiveWithoutCompany(ctx context.Context, principal Principal, permission Permission) (EffectivePermission, error) {
	if s == nil || !principal.MFAAuthenticated || principal.TenantID == uuid.Nil || principal.UserID == uuid.Nil || permission == "" {
		return EffectivePermission{}, nil
	}
	if s.permissions == nil {
		return EffectivePermission{Allowed: s.policy.Allows(principal.Roles, permission), RecordScope: RecordScopeAll}, nil
	}
	moduleCode, action, ok := splitPermission(permission)
	if !ok {
		return EffectivePermission{}, nil
	}
	eff, err := s.permissions.ResolveEffectivePermission(ctx, principal.TenantID, principal.UserID, uuid.Nil, moduleCode, action)
	if err != nil {
		return EffectivePermission{}, fmt.Errorf("%w: %v", ErrGroupResolutionFailed, err)
	}
	if !eff.Allowed {
		return EffectivePermission{}, nil
	}
	if eff.RecordScope == RecordScopeOwn {
		return EffectivePermission{}, ErrRecordScopeUnsupported
	}
	return EffectivePermission{Allowed: true, RecordScope: RecordScopeAll}, nil
}

// EffectivePermissionAnywhereChecker responde se o usuário tem
// module_code/action concedida em algum vínculo×concessão do tenant, sem se
// restringir à empresa ativa da sessão (ADR 0068 D5.2, passo 1: "ausência da
// ação em qualquer empresa/vínculo"). Implementado por
// internal/modules/identity sob RLS.
type EffectivePermissionAnywhereChecker interface {
	HasEffectivePermissionAnywhere(ctx context.Context, tenantID, userID uuid.UUID, moduleCode, action string) (bool, error)
}

// AllowsEffectiveAnywhere resolve o passo 1 do ADR 0068 D5.2: existe a
// permissão em algum lugar do tenant (qualquer vínculo×concessão
// compatível), sem autorizar por si nenhuma operação em um alvo específico.
// Quando não há resolver de permissão efetiva configurado (RolePolicy
// estático), cai no mesmo AllowsEffective de sempre — não há noção de
// "em algum lugar" fora do modelo de grupos.
func (s *Service) AllowsEffectiveAnywhere(ctx context.Context, principal Principal, permission Permission) (bool, error) {
	if s == nil || !principal.MFAAuthenticated || principal.TenantID == uuid.Nil || principal.UserID == uuid.Nil || permission == "" {
		return false, nil
	}
	checker, ok := s.permissions.(EffectivePermissionAnywhereChecker)
	if !ok {
		return s.policy.Allows(principal.Roles, permission), nil
	}
	moduleCode, action, ok := splitPermission(permission)
	if !ok {
		return false, nil
	}
	exists, err := checker.HasEffectivePermissionAnywhere(ctx, principal.TenantID, principal.UserID, moduleCode, action)
	if err != nil {
		return false, fmt.Errorf("%w: %v", ErrGroupResolutionFailed, err)
	}
	return exists, nil
}

type recordScopeContextKey struct{}

// WithRecordScope fixa o alcance de registro já resolvido (ADR 0056 §1) no
// contexto da requisição, para que o caso de uso filtre por dono quando for
// "own". Nunca deve ser preenchido a partir de header ou corpo do cliente.
func WithRecordScope(ctx context.Context, scope string) context.Context {
	return context.WithValue(ctx, recordScopeContextKey{}, scope)
}

// RecordScopeFromContext devolve o alcance fixado por WithRecordScope. A
// ausência é falha fechada: nenhum caso de uso deve assumir "all" por padrão
// quando o middleware não resolveu nada.
func RecordScopeFromContext(ctx context.Context) (string, error) {
	scope, ok := ctx.Value(recordScopeContextKey{}).(string)
	if !ok || (scope != RecordScopeAll && scope != RecordScopeOwn) {
		return "", ErrScopeUnavailable
	}
	return scope, nil
}
