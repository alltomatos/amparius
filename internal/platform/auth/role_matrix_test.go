package auth

import "testing"

// TestDefaultRolePolicyFullMatrix é a matriz papel×permissão exigida pelo
// ADR 0048 (AUTH-01C): para cada papel de tenant (owner, admin, manager,
// operator, auditor) e cada auth.Permission existente, um caso positivo ou
// negativo explícito. allowed é a lista fechada de permissões esperadas para
// o papel; qualquer outra permissão do universo deve ser negada (ex.:
// operator nunca alcança entitlement:write).
func TestDefaultRolePolicyFullMatrix(t *testing.T) {
	policy, err := DefaultRolePolicy()
	if err != nil {
		t.Fatal(err)
	}

	universe := []Permission{
		PermissionIdentityRead, PermissionIdentityWrite,
		PermissionContextRead,
		PermissionEntitlementRead, PermissionEntitlementWrite,
		PermissionPartyRead, PermissionPartyWrite,
		PermissionCatalogRead, PermissionCatalogWrite,
		PermissionFinanceRead, PermissionFinanceWrite, PermissionFinancePost,
		PermissionFuneralRead, PermissionFuneralWrite,
	}

	// allowed documenta o desenho atual de DefaultRolePolicy como contrato
	// explícito: owner/admin têm controle total (inclui entitlement);
	// manager opera o negócio (sem identity/entitlement); operator executa
	// o dia a dia (sem catalog:write/finance:write, mas com finance:post);
	// auditor só lê, nunca escreve nem posta.
	allowed := map[string]map[Permission]bool{
		"owner": {
			PermissionIdentityRead: true, PermissionIdentityWrite: true,
			PermissionContextRead:      true,
			PermissionEntitlementRead:  true,
			PermissionEntitlementWrite: true,
			PermissionPartyRead:        true, PermissionPartyWrite: true,
			PermissionCatalogRead: true, PermissionCatalogWrite: true,
			PermissionFinanceRead: true, PermissionFinanceWrite: true, PermissionFinancePost: true,
			PermissionFuneralRead: true, PermissionFuneralWrite: true,
		},
		"admin": {
			PermissionIdentityRead: true, PermissionIdentityWrite: true,
			PermissionContextRead:      true,
			PermissionEntitlementRead:  true,
			PermissionEntitlementWrite: true,
			PermissionPartyRead:        true, PermissionPartyWrite: true,
			PermissionCatalogRead: true, PermissionCatalogWrite: true,
			PermissionFinanceRead: true, PermissionFinanceWrite: true, PermissionFinancePost: true,
			PermissionFuneralRead: true, PermissionFuneralWrite: true,
		},
		"manager": {
			PermissionContextRead: true,
			PermissionPartyRead:   true, PermissionPartyWrite: true,
			PermissionCatalogRead: true, PermissionCatalogWrite: true,
			PermissionFinanceRead: true, PermissionFinanceWrite: true, PermissionFinancePost: true,
			PermissionFuneralRead: true, PermissionFuneralWrite: true,
		},
		"operator": {
			PermissionPartyRead: true, PermissionPartyWrite: true,
			PermissionCatalogRead: true,
			PermissionFinanceRead: true, PermissionFinancePost: true,
			PermissionFuneralRead: true, PermissionFuneralWrite: true,
		},
		"auditor": {
			PermissionIdentityRead:    true,
			PermissionEntitlementRead: true,
			PermissionPartyRead:       true,
			PermissionCatalogRead:     true,
			PermissionFinanceRead:     true,
			PermissionFuneralRead:     true,
		},
	}

	for _, role := range []string{"owner", "admin", "manager", "operator", "auditor"} {
		for _, permission := range universe {
			want := allowed[role][permission]
			if got := policy.Allows([]string{role}, permission); got != want {
				t.Errorf("role=%s permission=%s got=%v want=%v", role, permission, got, want)
			}
		}
	}

	// Casos negativos citados explicitamente pelo parecer: operator nunca
	// alcança entitlement:write, e nenhum papel de tenant alcança uma
	// permissão de plataforma.
	if policy.Allows([]string{"operator"}, PermissionEntitlementWrite) {
		t.Fatal("operator nunca deve alcançar entitlement:write")
	}
	if policy.Allows([]string{"auditor"}, PermissionFinanceWrite) {
		t.Fatal("auditor nunca deve escrever (finance:write)")
	}
	for _, role := range []string{"owner", "admin", "manager", "operator", "auditor"} {
		if policy.Allows([]string{role}, PermissionPlatformRead) || policy.Allows([]string{role}, PermissionPlatformWrite) {
			t.Fatalf("papel de tenant %q nunca deve alcançar permissão de plataforma", role)
		}
	}

	// Papel desconhecido e permissão vazia são sempre negados (deny-by-default).
	if policy.Allows([]string{"papel-inexistente"}, PermissionPartyRead) {
		t.Fatal("papel inexistente deveria ser negado")
	}
	if policy.Allows([]string{"owner"}, Permission("")) {
		t.Fatal("permissão vazia deveria ser negada mesmo para owner")
	}
}

// TestDefaultPlatformRolePolicyFullMatrix completa a matriz com platform_admin:
// único papel que alcança platform:read/platform:write, e nunca alcança
// nenhuma permissão de tenant (prova simétrica à disjunção já exercitada em
// TestPlatformPolicyIsDisjointFromTenantRoles, agora sobre todo o universo).
func TestDefaultPlatformRolePolicyFullMatrix(t *testing.T) {
	policy, err := DefaultPlatformRolePolicy()
	if err != nil {
		t.Fatal(err)
	}

	if !policy.Allows([]string{RolePlatformAdmin}, PermissionPlatformRead) {
		t.Fatal("platform_admin deveria ler")
	}
	if !policy.Allows([]string{RolePlatformAdmin}, PermissionPlatformWrite) {
		t.Fatal("platform_admin deveria escrever")
	}

	tenantUniverse := []Permission{
		PermissionIdentityRead, PermissionIdentityWrite,
		PermissionContextRead,
		PermissionEntitlementRead, PermissionEntitlementWrite,
		PermissionPartyRead, PermissionPartyWrite,
		PermissionCatalogRead, PermissionCatalogWrite,
		PermissionFinanceRead, PermissionFinanceWrite, PermissionFinancePost,
		PermissionFuneralRead, PermissionFuneralWrite,
	}
	for _, permission := range tenantUniverse {
		if policy.Allows([]string{RolePlatformAdmin}, permission) {
			t.Fatalf("platform_admin nunca deve alcançar permissão de tenant %q", permission)
		}
	}
	for _, role := range []string{"owner", "admin", "manager", "operator", "auditor"} {
		if policy.Allows([]string{role}, PermissionPlatformRead) {
			t.Fatalf("papel de tenant %q não existe na política de plataforma", role)
		}
	}
}
