package identity_test

import (
	"sort"
	"testing"

	"github.com/alltomatos/amparius/internal/platform/auth"
)

// TestRBAC01ASeedMatrixMatchesDefaultRolePolicy prova que a matriz papel ->
// permissões hardcodificada em jsonb na migration 0048
// (identity.seed_rbac_groups, v_role_permissions) é idêntica à política Go
// (auth.DefaultRolePolicy). Não há mecanismo seguro para importar Go em SQL
// nesta fatia (ADR 0056 não pede isso), então a paridade é garantida por
// este teste: qualquer mudança em DefaultRolePolicy sem a migration
// correspondente quebra aqui, em vez de causar drift silencioso entre o
// contrato antigo (role/user_role) e os grupos novos.
//
// Se este teste falhar após alterar auth.DefaultRolePolicy, atualize
// v_role_permissions em migrations/0048_identity_rbac_groups.sql (uma NOVA
// migração, pois a 0048 já pode estar aplicada) para igualar a matriz.
func TestRBAC01ASeedMatrixMatchesDefaultRolePolicy(t *testing.T) {
	policy, err := auth.DefaultRolePolicy()
	if err != nil {
		t.Fatal(err)
	}

	// Cópia literal de v_role_permissions na migration 0048.
	sqlMatrix := map[string][]string{
		"owner": {
			"identity:read", "identity:write", "party:read", "party:write",
			"catalog:read", "catalog:write", "finance:read", "finance:write",
			"finance:post", "funeral:read", "funeral:write", "inventory:read",
			"inventory:write", "context:read", "entitlement:read", "entitlement:write",
		},
		"admin": {
			"identity:read", "identity:write", "party:read", "party:write",
			"catalog:read", "catalog:write", "finance:read", "finance:write",
			"finance:post", "funeral:read", "funeral:write", "inventory:read",
			"inventory:write", "context:read", "entitlement:read", "entitlement:write",
		},
		"manager": {
			"context:read", "party:read", "party:write", "catalog:read",
			"catalog:write", "finance:read", "finance:write", "finance:post",
			"funeral:read", "funeral:write", "inventory:read", "inventory:write",
		},
		"operator": {
			"party:read", "party:write", "catalog:read", "finance:read",
			"finance:post", "funeral:read", "funeral:write", "inventory:read",
			"inventory:write",
		},
		"auditor": {
			"identity:read", "entitlement:read", "party:read", "catalog:read",
			"finance:read", "funeral:read", "inventory:read",
		},
	}

	universe := []auth.Permission{
		auth.PermissionIdentityRead, auth.PermissionIdentityWrite,
		auth.PermissionContextRead,
		auth.PermissionEntitlementRead, auth.PermissionEntitlementWrite,
		auth.PermissionPartyRead, auth.PermissionPartyWrite,
		auth.PermissionCatalogRead, auth.PermissionCatalogWrite,
		auth.PermissionFinanceRead, auth.PermissionFinanceWrite, auth.PermissionFinancePost,
		auth.PermissionFuneralRead, auth.PermissionFuneralWrite,
		auth.PermissionInventoryRead, auth.PermissionInventoryWrite,
	}

	for role, sqlPermissions := range sqlMatrix {
		sqlSet := make(map[string]bool, len(sqlPermissions))
		for _, p := range sqlPermissions {
			sqlSet[p] = true
		}

		for _, permission := range universe {
			wantFromGo := policy.Allows([]string{role}, permission)
			gotFromSQL := sqlSet[string(permission)]
			if wantFromGo != gotFromSQL {
				t.Errorf("drift role=%s permission=%s: DefaultRolePolicy=%v seed_rbac_groups(0048)=%v",
					role, permission, wantFromGo, gotFromSQL)
			}
		}
	}

	gotRoles := make([]string, 0, len(sqlMatrix))
	for role := range sqlMatrix {
		gotRoles = append(gotRoles, role)
	}
	sort.Strings(gotRoles)
	wantRoles := []string{"admin", "auditor", "manager", "operator", "owner"}
	if len(gotRoles) != len(wantRoles) {
		t.Fatalf("papeis na migration 0048 = %v, esperado %v", gotRoles, wantRoles)
	}
	for i := range wantRoles {
		if gotRoles[i] != wantRoles[i] {
			t.Fatalf("papeis na migration 0048 = %v, esperado %v", gotRoles, wantRoles)
		}
	}
}
