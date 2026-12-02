package auth

import (
	"context"
	"encoding/json"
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
	stub := &gateStub{effective: EffectivePermission{Allowed: true, RecordScope: RecordScopeOwn}}
	service := newStubGateService(t, stub)
	handler := Require(service, PermissionPartyRead, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scope, err := RecordScopeFromContext(r.Context())
		if err != nil || scope != RecordScopeOwn {
			t.Errorf("record_scope = %q/%v, esperado own", scope, err)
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
