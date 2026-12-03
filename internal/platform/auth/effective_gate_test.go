package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

// gateStub carrega a resposta que o middleware deve receber do gate real
// (permissão efetiva, `pver` e revogação), sem banco.
type gateStub struct {
	effective  EffectivePermission
	effErr     error
	versionErr error
	revoked    []string
	called     bool
}

// stubService embute o *Service real (Autenticate/Gate/Policy preservados) e
// sombreia só os métodos que o middleware Require consulta, para provar o
// caminho HTTP sem depender de Postgres (ADR 0056 §1/§3, RBAC-01B).
type stubService struct {
	*Service
	stub *gateStub
}

func (s *stubService) AllowsEffective(context.Context, Principal, Permission) (EffectivePermission, error) {
	s.stub.called = true
	return s.stub.effective, s.stub.effErr
}

func (s *stubService) CheckPermissionVersion(context.Context, Principal) error {
	return s.stub.versionErr
}

func (s *stubService) RevokeSessions(_ context.Context, _ Principal, reason string) error {
	s.stub.revoked = append(s.stub.revoked, reason)
	return nil
}

// newStubGateService monta o Service real a partir do token de teste e o
// embrulha no stub.
func newStubGateService(t *testing.T, stub *gateStub) *stubService {
	t.Helper()
	service, _, _, _ := testService(t, "operator", true, true)
	return &stubService{Service: service, stub: stub}
}

func stubGateRequest(handler http.Handler) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/parties", nil)
	req.Header.Set("Authorization", "Bearer opaque-test-token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func decodeAuthError(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("corpo de erro não é JSON: %v (%s)", err, rec.Body.String())
	}
	return body
}

func TestRequireUsaPermissaoEfetivaDoGate(t *testing.T) {
	stub := &gateStub{effective: EffectivePermission{Allowed: true, RecordScope: RecordScopeAll}}
	service := newStubGateService(t, stub)
	handler := Require(service, PermissionPartyRead, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scope, err := RecordScopeFromContext(r.Context())
		if err != nil || scope != RecordScopeAll {
			t.Errorf("record_scope = %q/%v, esperado all", scope, err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	rec := stubGateRequest(handler)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, esperado 204", rec.Code)
	}
	if !stub.called {
		t.Fatal("AllowsEffective não foi consultado")
	}
}

// TestRequireRecordScopeOwnFailClosed garante que "own" nunca vira acesso
// total: sem filtro por dono no módulo de negócio, o middleware recusa
// (rework #146, bloqueador 3).
func TestRequireRecordScopeOwnFailClosed(t *testing.T) {
	stub := &gateStub{effErr: ErrRecordScopeUnsupported}
	service := newStubGateService(t, stub)
	handler := Require(service, PermissionPartyRead, nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("handler não deveria rodar com record_scope own sem filtro")
	}))
	rec := stubGateRequest(handler)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, esperado 403", rec.Code)
	}
	if code := decodeAuthError(t, rec)["code"]; code != "RECORD_SCOPE_UNSUPPORTED" {
		t.Fatalf("código = %v, esperado RECORD_SCOPE_UNSUPPORTED", code)
	}
}

// effectiveResolverFunc é o adaptador do EffectivePermissionResolver para o
// teste do caminho real de AllowsEffective.
type effectiveResolverFunc func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, string) (EffectivePermission, error)

func (f effectiveResolverFunc) ResolveEffectivePermission(ctx context.Context, tenantID, userID, companyID uuid.UUID, moduleCode, action string) (EffectivePermission, error) {
	return f(ctx, tenantID, userID, companyID, moduleCode, action)
}

// TestAllowsEffectiveRecusaOwnNoResolverReal prova a mesma regra no Service
// real (não no double): resolver devolve "own" e AllowsEffective falha fechado.
func TestAllowsEffectiveRecusaOwnNoResolverReal(t *testing.T) {
	service, _, tenantID, companyID := testService(t, "operator", true, true)
	service.SetEffectivePermissions(effectiveResolverFunc(func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, string) (EffectivePermission, error) {
		return EffectivePermission{Allowed: true, RecordScope: RecordScopeOwn}, nil
	}))
	principal := Principal{
		Subject: "subject-1", UserID: uuid.Must(uuid.NewV7()),
		TenantID: tenantID, CompanyID: companyID, MFAAuthenticated: true,
	}
	_, err := service.AllowsEffective(context.Background(), principal, PermissionPartyRead)
	if !errors.Is(err, ErrRecordScopeUnsupported) {
		t.Fatalf("own deveria ser recusado como não suportado, veio %v", err)
	}
}

func TestRequireFalhaDeLeituraDeGrupoBloqueiaComCodigoProprio(t *testing.T) {
	stub := &gateStub{effErr: ErrGroupResolutionFailed}
	service := newStubGateService(t, stub)
	handler := Require(service, PermissionPartyRead, nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("handler não deveria rodar quando a resolução falha")
	}))
	rec := stubGateRequest(handler)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, esperado 503", rec.Code)
	}
	if code := decodeAuthError(t, rec)["code"]; code != "PERMISSION_RESOLUTION_FAILED" {
		t.Fatalf("código = %v, esperado PERMISSION_RESOLUTION_FAILED", code)
	}
}

func TestRequireNegacaoSemErroEh403(t *testing.T) {
	stub := &gateStub{effective: EffectivePermission{Allowed: false}}
	service := newStubGateService(t, stub)
	handler := Require(service, PermissionPartyRead, nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("handler não deveria rodar sem permissão")
	}))
	rec := stubGateRequest(handler)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, esperado 403", rec.Code)
	}
	if code := decodeAuthError(t, rec)["code"]; code != "PERMISSION_DENIED" {
		t.Fatalf("código = %v, esperado PERMISSION_DENIED", code)
	}
}

func TestRequirePverDivergenteRevogaSessaoEResponde403(t *testing.T) {
	stub := &gateStub{
		effective:  EffectivePermission{Allowed: true, RecordScope: RecordScopeAll},
		versionErr: ErrPermissionVersionMismatch,
	}
	service := newStubGateService(t, stub)
	handler := Require(service, PermissionPartyRead, nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("handler não deveria rodar com pver divergente")
	}))
	rec := stubGateRequest(handler)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, esperado 403", rec.Code)
	}
	if code := decodeAuthError(t, rec)["code"]; code != "PERMISSION_VERSION_MISMATCH" {
		t.Fatalf("código = %v, esperado PERMISSION_VERSION_MISMATCH", code)
	}
	if len(stub.revoked) != 1 || stub.revoked[0] != "permission_version_mismatch" {
		t.Fatalf("família de refresh não foi revogada: %v", stub.revoked)
	}
}

// TestRequirePverDivergenteComPermissaoPerdidaAindaEhMismatch cobre o FAIL do
// smoke final de RBAC-01B/0055: quando o usuário perdeu o último
// grupo/permissão (AllowsEffective nega) e o token é stale (pver divergente),
// a resposta contratada é PERMISSION_VERSION_MISMATCH, não PERMISSION_DENIED.
// O middleware precisa verificar `pver` antes de resolver a permissão
// efetiva para não vazar, por diferença de código de erro, se a negação é
// por falta de permissão ou por sessão revogada.
func TestRequirePverDivergenteComPermissaoPerdidaAindaEhMismatch(t *testing.T) {
	stub := &gateStub{
		effective:  EffectivePermission{Allowed: false},
		versionErr: ErrPermissionVersionMismatch,
	}
	service := newStubGateService(t, stub)
	handler := Require(service, PermissionPartyRead, nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("handler não deveria rodar com pver divergente e sem permissão")
	}))
	rec := stubGateRequest(handler)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, esperado 403", rec.Code)
	}
	if code := decodeAuthError(t, rec)["code"]; code != "PERMISSION_VERSION_MISMATCH" {
		t.Fatalf("código = %v, esperado PERMISSION_VERSION_MISMATCH (não PERMISSION_DENIED)", code)
	}
	if len(stub.revoked) != 1 || stub.revoked[0] != "permission_version_mismatch" {
		t.Fatalf("família de refresh não foi revogada: %v", stub.revoked)
	}
	if stub.called {
		t.Fatal("AllowsEffective não deveria ser consultado quando pver já diverge: pver é verificado primeiro")
	}
}

func TestRequireFalhaAoVerificarPverBloqueiaCom503(t *testing.T) {
	stub := &gateStub{
		effective:  EffectivePermission{Allowed: true, RecordScope: RecordScopeAll},
		versionErr: ErrPermissionVersionCheckFailed,
	}
	service := newStubGateService(t, stub)
	handler := Require(service, PermissionPartyRead, nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("handler não deveria rodar quando a verificação de pver falha")
	}))
	rec := stubGateRequest(handler)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, esperado 503", rec.Code)
	}
	if len(stub.revoked) != 0 {
		t.Fatalf("falha de leitura não revoga sessão: %v", stub.revoked)
	}
}

func TestRequireAuthenticatedTambemConferePver(t *testing.T) {
	stub := &gateStub{versionErr: ErrPermissionVersionMismatch}
	service := newStubGateService(t, stub)
	handler := RequireAuthenticated(service, nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("handler não deveria rodar com pver divergente")
	}))
	rec := stubGateRequest(handler)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, esperado 403", rec.Code)
	}
	if len(stub.revoked) != 1 {
		t.Fatalf("RequireAuthenticated precisa revogar a família: %v", stub.revoked)
	}
}

var _ = uuid.Nil
