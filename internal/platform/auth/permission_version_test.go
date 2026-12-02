package auth

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// fakeVersionChecker permite exercitar CheckPermissionVersion/RevokeSessions
// sem banco, fixando o contrato fail-closed da ADR 0056 §3 (RBAC-01B).
type fakeVersionChecker struct {
	version    int
	versionErr error
	revoked    []string
	revokeErr  error
}

func (f *fakeVersionChecker) PermissionVersion(context.Context, uuid.UUID, uuid.UUID) (int, error) {
	return f.version, f.versionErr
}

func (f *fakeVersionChecker) RevokeSessions(_ context.Context, _, _ uuid.UUID, reason string) error {
	f.revoked = append(f.revoked, reason)
	return f.revokeErr
}

func TestCheckPermissionVersionSemCheckerNaoBloqueia(t *testing.T) {
	service := &Service{}
	principal := Principal{TenantID: uuid.Must(uuid.NewV7()), UserID: uuid.Must(uuid.NewV7())}
	if err := service.CheckPermissionVersion(context.Background(), principal); err != nil {
		t.Fatalf("sem verificador configurado o comportamento anterior (ADR 0024) deve continuar: %v", err)
	}
}

func TestCheckPermissionVersionIgualAceita(t *testing.T) {
	fake := &fakeVersionChecker{version: 7}
	service := &Service{versions: fake}
	principal := Principal{
		TenantID: uuid.Must(uuid.NewV7()), UserID: uuid.Must(uuid.NewV7()),
		PermissionVersion: 7,
	}
	if err := service.CheckPermissionVersion(context.Background(), principal); err != nil {
		t.Fatalf("pver igual ao persistido deveria ser aceito: %v", err)
	}
}

func TestCheckPermissionVersionDivergenteRevogaDistintoDeSemPermissao(t *testing.T) {
	fake := &fakeVersionChecker{version: 9}
	service := &Service{versions: fake}
	principal := Principal{
		TenantID: uuid.Must(uuid.NewV7()), UserID: uuid.Must(uuid.NewV7()),
		PermissionVersion: 8,
	}
	err := service.CheckPermissionVersion(context.Background(), principal)
	if !errors.Is(err, ErrPermissionVersionMismatch) {
		t.Fatalf("esperava ErrPermissionVersionMismatch, veio %v", err)
	}
	// Divergência de versão NÃO é "sem permissão": o middleware responde 403
	// com código próprio e revoga a família, nunca PERMISSION_DENIED.
	if errors.Is(err, ErrPermissionDenied) {
		t.Fatal("divergência de pver não pode ser confundida com negação de permissão")
	}
}

func TestCheckPermissionVersionFalhaDeLeituraBloqueia(t *testing.T) {
	fake := &fakeVersionChecker{versionErr: errors.New("conexão caiu")}
	service := &Service{versions: fake}
	principal := Principal{
		TenantID: uuid.Must(uuid.NewV7()), UserID: uuid.Must(uuid.NewV7()),
		PermissionVersion: 1,
	}
	err := service.CheckPermissionVersion(context.Background(), principal)
	if !errors.Is(err, ErrPermissionVersionCheckFailed) {
		t.Fatalf("falha de leitura deveria ser ErrPermissionVersionCheckFailed, veio %v", err)
	}
	if errors.Is(err, ErrPermissionVersionMismatch) || errors.Is(err, ErrPermissionDenied) {
		t.Fatal("falha de leitura não pode virar 'sessão revogada' nem 'sem permissão'")
	}
}

func TestCheckPermissionVersionSemEscopoEhNegada(t *testing.T) {
	service := &Service{versions: &fakeVersionChecker{version: 1}}
	if err := service.CheckPermissionVersion(context.Background(), Principal{}); !errors.Is(err, ErrScopeForbidden) {
		t.Fatalf("principal sem tenant/usuário deveria ser ErrScopeForbidden, veio %v", err)
	}
}

func TestRevokeSessionsUsaMotivoDeAuditoria(t *testing.T) {
	fake := &fakeVersionChecker{version: 3}
	service := &Service{versions: fake}
	principal := Principal{
		TenantID: uuid.Must(uuid.NewV7()), UserID: uuid.Must(uuid.NewV7()),
		PermissionVersion: 2,
	}
	if err := service.RevokeSessions(context.Background(), principal, "permission_version_mismatch"); err != nil {
		t.Fatalf("revogação falhou: %v", err)
	}
	if len(fake.revoked) != 1 || fake.revoked[0] != "permission_version_mismatch" {
		t.Fatalf("motivo de revogação não propagado: %v", fake.revoked)
	}
}
