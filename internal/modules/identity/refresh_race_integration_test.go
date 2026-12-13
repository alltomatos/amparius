package identity_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/google/uuid"
)

// ageRotatedTokens joga todas as rotações já ocorridas do tenant para fora da
// janela de corrida (refreshRaceWindow), sem tocar em revoked_at. É o
// equivalente, no banco, a "passaram-se minutos desde a rotação" — evita um
// sleep real de 15 s no teste e não altera nenhuma decisão de revogação.
func (f *loginFixture) ageRotatedTokens(t *testing.T, tenantID uuid.UUID) {
	t.Helper()
	if _, err := f.adminPool.Exec(context.Background(), `
		UPDATE identity.refresh_token
		   SET rotated_at = now() - interval '5 minutes'
		 WHERE tenant_id = $1 AND rotated_at IS NOT NULL`, tenantID); err != nil {
		t.Fatalf("envelhecer rotações: %v", err)
	}
}

// countRefreshRows devolve quantos refresh tokens da família existem e quantos
// estão revogados, direto pelo pool administrativo (fora da RLS, só leitura de
// prova) — a família inteira do teste pertence ao tenant indicado.
func (f *loginFixture) countRefreshRows(t *testing.T, tenantID uuid.UUID) (total, revoked int) {
	t.Helper()
	if err := f.adminPool.QueryRow(context.Background(), `
		SELECT count(*), count(*) FILTER (WHERE revoked_at IS NOT NULL)
		  FROM identity.refresh_token
		 WHERE tenant_id = $1`, tenantID).Scan(&total, &revoked); err != nil {
		t.Fatalf("contar refresh tokens: %v", err)
	}
	return total, revoked
}

// countReuseAudit conta auditorias refresh_reuse_detected do tenant — prova de
// que a corrida benigna não grava auditoria de reuso e o reuso real grava
// exatamente uma.
func (f *loginFixture) countReuseAudit(t *testing.T, tenantID uuid.UUID) int {
	t.Helper()
	var count int
	if err := f.adminPool.QueryRow(context.Background(), `
		SELECT count(*)
		  FROM identity.login_audit
		 WHERE tenant_id = $1 AND result = $2`,
		tenantID, string(identity.LoginAuditRefreshReuseDetect)).Scan(&count); err != nil {
		t.Fatalf("contar auditoria de reuso: %v", err)
	}
	return count
}

// TestRefreshRaceWindowTwoTabsKeepFamilyAlive cobre o fato da homologação de
// 13/12/2026 (docs/qa/hml-78nd6dma-b30c585-2026-12-13.md): duas abas com o
// mesmo refresh token disparam refresh concorrente e a perdedora não pode
// derrubar a sessão. Com a emenda do ADR 0048, a perdedora recebe
// ErrRefreshRace (409 REFRESH_RACE), a família continua viva e o token da
// vencedora segue utilizável; nenhuma auditoria de reuso é gravada.
func TestRefreshRaceWindowTwoTabsKeepFamilyAlive(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboard(t, "refresh-race-tabs-"+uuid.NewString())
	session := f.activate(t, owner, "Refresh-Race-Tabs-123!")

	type raceResult struct {
		session identity.SessionResult
		err     error
	}
	results := make(chan raceResult, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Chaves de idempotência distintas: são duas abas, não um retry de
			// rede do mesmo pedido. Sem chave alguma o cache não interfere.
			rotated, err := f.service.Refresh(f.ctx, session.RefreshToken, nil, "")
			results <- raceResult{session: rotated, err: err}
		}()
	}
	wg.Wait()
	close(results)

	var winners, races int
	var winner identity.SessionResult
	for result := range results {
		switch {
		case result.err == nil:
			winners++
			winner = result.session
		case errors.Is(result.err, identity.ErrRefreshRace):
			races++
			if result.session.AccessToken != "" || result.session.RefreshToken != "" {
				t.Fatalf("perdedora da corrida não pode receber token: %+v", result.session)
			}
		default:
			t.Fatalf("erro inesperado na corrida de refresh: %v", result.err)
		}
	}
	if winners != 1 || races != 1 {
		t.Fatalf("corrida de refresh: winners=%d races=%d (esperado 1 e 1)", winners, races)
	}

	// Família viva: nenhuma linha revogada e o token vencedor continua
	// rotacionando normalmente (a sessão não caiu).
	if _, revoked := f.countRefreshRows(t, owner.TenantID); revoked != 0 {
		t.Fatalf("corrida benigna não pode revogar nenhuma linha; revogadas=%d", revoked)
	}
	if audit := f.countReuseAudit(t, owner.TenantID); audit != 0 {
		t.Fatalf("corrida benigna não pode gravar auditoria de reuso; linhas=%d", audit)
	}
	afterRace, err := f.service.Refresh(f.ctx, winner.RefreshToken, nil, "")
	if err != nil {
		t.Fatalf("token vencedor deveria continuar utilizável após a corrida: %v", err)
	}
	if afterRace.RefreshToken == "" || afterRace.CompanyID != owner.CompanyID {
		t.Fatalf("sessão do vencedor após a corrida inesperada: %+v", afterRace)
	}
}

// TestRefreshReplayOutsideWindowRevokesFamily cobre o outro lado da janela:
// replay do mesmo token antigo depois de refreshRaceWindow é reuso de verdade —
// 401 REFRESH_REUSE_DETECTED, família revogada e auditoria gravada.
func TestRefreshReplayOutsideWindowRevokesFamily(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboard(t, "refresh-race-stale-"+uuid.NewString())
	session := f.activate(t, owner, "Refresh-Race-Stale-456!")

	rotated, err := f.service.Refresh(f.ctx, session.RefreshToken, nil, "")
	if err != nil {
		t.Fatalf("rotação inicial: %v", err)
	}
	f.ageRotatedTokens(t, owner.TenantID)

	if _, err := f.service.Refresh(f.ctx, session.RefreshToken, nil, ""); !errors.Is(err, identity.ErrRefreshReuseDetected) {
		t.Fatalf("replay fora da janela deveria devolver ErrRefreshReuseDetected, obtido %v", err)
	}
	if total, revoked := f.countRefreshRows(t, owner.TenantID); total == 0 || revoked != total {
		t.Fatalf("reuso deveria revogar a família inteira: total=%d revogados=%d", total, revoked)
	}
	if audit := f.countReuseAudit(t, owner.TenantID); audit != 1 {
		t.Fatalf("reuso deveria gravar exatamente 1 auditoria refresh_reuse_detected; obtido %d", audit)
	}
	if _, err := f.service.Refresh(f.ctx, rotated.RefreshToken, nil, ""); !errors.Is(err, identity.ErrRefreshInvalid) {
		t.Fatalf("token da mesma família revogada deveria devolver ErrRefreshInvalid, obtido %v", err)
	}
}

// TestRefreshFamilyRevokedIsNeverARace prova o fail-closed da janela: mesmo com
// rotated_at recente, uma família que já tem revogação explícita não pode ser
// mascarada como corrida — continua sendo reuso.
func TestRefreshFamilyRevokedIsNeverARace(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboard(t, "refresh-race-revoked-"+uuid.NewString())
	session := f.activate(t, owner, "Refresh-Race-Revoked-789!")

	if _, err := f.service.Refresh(f.ctx, session.RefreshToken, nil, ""); err != nil {
		t.Fatalf("rotação inicial: %v", err)
	}
	// Revoga só o token vivo da família (o novo), simulando uma decisão de
	// família que não passou pelo token antigo — o antigo fica rotated_at
	// recente e revoked_at nulo.
	if _, err := f.adminPool.Exec(context.Background(), `
		UPDATE identity.refresh_token
		   SET revoked_at = now(), revoked_reason = 'test_family_revoked'
		 WHERE tenant_id = $1 AND rotated_at IS NULL`, owner.TenantID); err != nil {
		t.Fatalf("revogar token vivo: %v", err)
	}

	if _, err := f.service.Refresh(f.ctx, session.RefreshToken, nil, ""); !errors.Is(err, identity.ErrRefreshReuseDetected) {
		t.Fatalf("família revogada nunca é corrida; esperava ErrRefreshReuseDetected, obtido %v", err)
	}
}

// TestRefreshFamilyRevokedByLogoutRejectsReplay cobre o caso (c) do cartão:
// família revogada por logout -> 401 REFRESH_INVALID para qualquer token dela,
// inclusive um replay imediato (revogação explícita vence a janela).
func TestRefreshFamilyRevokedByLogoutRejectsReplay(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboard(t, "refresh-race-logout-"+uuid.NewString())
	session := f.activate(t, owner, "Refresh-Race-Logout-321!")

	if err := f.service.Logout(f.ctx, owner.OwnerUserID, session.RefreshToken); err != nil {
		t.Fatalf("logout: %v", err)
	}
	if _, err := f.service.Refresh(f.ctx, session.RefreshToken, nil, ""); !errors.Is(err, identity.ErrRefreshInvalid) {
		t.Fatalf("família revogada por logout deveria devolver ErrRefreshInvalid, obtido %v", err)
	}
	if audit := f.countReuseAudit(t, owner.TenantID); audit != 0 {
		t.Fatalf("logout não é reuso; auditoria refresh_reuse_detected=%d", audit)
	}
}

// TestRefreshIdempotencyKeyReplayReturnsSameSession cobre o caso (d): repetir
// o POST com a mesma Idempotency-Key e o mesmo token devolve exatamente a
// mesma sessão, sem rotacionar de novo (nenhuma linha nova).
func TestRefreshIdempotencyKeyReplayReturnsSameSession(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboard(t, "refresh-race-idem-"+uuid.NewString())
	session := f.activate(t, owner, "Refresh-Race-Idem-654!")

	totalBefore, _ := f.countRefreshRows(t, owner.TenantID)
	key := "refresh-race-idem-" + uuid.NewString()
	first, err := f.service.Refresh(f.ctx, session.RefreshToken, nil, key)
	if err != nil {
		t.Fatalf("primeiro refresh: %v", err)
	}
	replay, err := f.service.Refresh(f.ctx, session.RefreshToken, nil, key)
	if err != nil {
		t.Fatalf("replay com a mesma chave: %v", err)
	}
	if replay.AccessToken != first.AccessToken || replay.RefreshToken != first.RefreshToken {
		t.Fatalf("replay deveria devolver a mesma sessão; first=%+v replay=%+v", first, replay)
	}
	totalAfter, _ := f.countRefreshRows(t, owner.TenantID)
	if totalAfter != totalBefore+1 {
		t.Fatalf("replay não pode rotacionar de novo: antes=%d depois=%d", totalBefore, totalAfter)
	}
}

// TestRefreshRaceDoesNotLeakAcrossTenants cobre o caso (e): a corrida (e o
// reuso real) de um tenant não toca sessão, família nem auditoria de outro.
func TestRefreshRaceDoesNotLeakAcrossTenants(t *testing.T) {
	f := newLoginFixture(t)
	ownerA := f.onboard(t, "refresh-race-tenant-a-"+uuid.NewString())
	ownerB := f.onboard(t, "refresh-race-tenant-b-"+uuid.NewString())
	sessionA := f.activate(t, ownerA, "Refresh-Race-Tenant-A-111!")
	sessionB := f.activate(t, ownerB, "Refresh-Race-Tenant-B-222!")

	// Corrida benigna em A, depois reuso real em A (fora da janela).
	if _, err := f.service.Refresh(f.ctx, sessionA.RefreshToken, nil, ""); err != nil {
		t.Fatalf("rotação de A: %v", err)
	}
	f.ageRotatedTokens(t, ownerA.TenantID)
	if _, err := f.service.Refresh(f.ctx, sessionA.RefreshToken, nil, ""); !errors.Is(err, identity.ErrRefreshReuseDetected) {
		t.Fatalf("reuso de A: %v", err)
	}

	// B intacto: família viva, sem auditoria de reuso e token utilizável.
	if _, revoked := f.countRefreshRows(t, ownerB.TenantID); revoked != 0 {
		t.Fatalf("tenant B não pode ter linhas revogadas por evento do tenant A; revogadas=%d", revoked)
	}
	if audit := f.countReuseAudit(t, ownerB.TenantID); audit != 0 {
		t.Fatalf("tenant B não pode herdar auditoria de reuso do tenant A; linhas=%d", audit)
	}
	rotatedB, err := f.service.Refresh(f.ctx, sessionB.RefreshToken, nil, "")
	if err != nil {
		t.Fatalf("token de B deveria continuar utilizável: %v", err)
	}
	if rotatedB.CompanyID != ownerB.CompanyID {
		t.Fatalf("refresh de B trocou de empresa: %s", rotatedB.CompanyID)
	}
}

// TestRefreshRaceHTTPContract prova o contrato HTTP (auth-login-v1, seção
// "POST /v1/auth/refresh"): a perdedora da corrida recebe 409 REFRESH_RACE, sem
// token no corpo e com Cache-Control: no-store; depois da janela, o mesmo
// replay é 401 REFRESH_REUSE_DETECTED.
func TestRefreshRaceHTTPContract(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboard(t, "refresh-race-http-"+uuid.NewString())
	session := f.activate(t, owner, "Refresh-Race-Http-852!")

	mux := http.NewServeMux()
	for _, route := range identity.PublicLoginRoutes(f.service, nil) {
		mux.Handle(route.Pattern, route.Handler)
	}
	postRefresh := func(refreshToken, idempotencyKey string) *httptest.ResponseRecorder {
		t.Helper()
		encoded, err := json.Marshal(map[string]any{"refreshToken": refreshToken})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/v1/auth/refresh", bytes.NewReader(encoded))
		req.Header.Set("Content-Type", "application/json")
		if idempotencyKey != "" {
			req.Header.Set("Idempotency-Key", idempotencyKey)
		}
		req.RemoteAddr = "198.51.100.240:1234"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	decode := func(rec *httptest.ResponseRecorder) map[string]any {
		t.Helper()
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("corpo não é JSON: %v (%s)", err, rec.Body.String())
		}
		return body
	}

	// Vencedora: 200 com o par novo.
	won := postRefresh(session.RefreshToken, "http-race-winner-"+uuid.NewString())
	if won.Code != http.StatusOK {
		t.Fatalf("refresh vencedor: %d %s", won.Code, won.Body.String())
	}
	winnerBody := decode(won)
	winnerToken, _ := winnerBody["refreshToken"].(string)
	if winnerToken == "" || winnerToken == session.RefreshToken {
		t.Fatalf("vencedor deveria receber um refresh token novo: %v", winnerBody)
	}

	// Perdedora (mesmo token antigo, dentro da janela): 409 REFRESH_RACE.
	lost := postRefresh(session.RefreshToken, "")
	if lost.Code != http.StatusConflict {
		t.Fatalf("perdedora deveria receber 409, obtido %d %s", lost.Code, lost.Body.String())
	}
	if got := lost.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control da perdedora = %q, esperado no-store", got)
	}
	lostBody := decode(lost)
	if code, _ := lostBody["code"].(string); code != "REFRESH_RACE" {
		t.Fatalf("code da perdedora = %v, esperado REFRESH_RACE", lostBody["code"])
	}
	if _, ok := lostBody["accessToken"]; ok {
		t.Fatalf("resposta 409 não pode trazer accessToken: %v", lostBody)
	}
	if _, ok := lostBody["refreshToken"]; ok {
		t.Fatalf("resposta 409 não pode trazer refreshToken: %v", lostBody)
	}
	if _, ok := lostBody["details"].(map[string]any); !ok {
		t.Fatalf("envelope deve manter details como objeto: %v", lostBody["details"])
	}

	// Replay fora da janela: 401 REFRESH_REUSE_DETECTED (e a família cai).
	f.ageRotatedTokens(t, owner.TenantID)
	reuse := postRefresh(session.RefreshToken, "")
	if reuse.Code != http.StatusUnauthorized {
		t.Fatalf("replay fora da janela deveria receber 401, obtido %d %s", reuse.Code, reuse.Body.String())
	}
	reuseBody := decode(reuse)
	if code, _ := reuseBody["code"].(string); code != "REFRESH_REUSE_DETECTED" {
		t.Fatalf("code do replay = %v, esperado REFRESH_REUSE_DETECTED", reuseBody["code"])
	}
	revoked := postRefresh(winnerToken, "")
	if revoked.Code != http.StatusUnauthorized {
		t.Fatalf("token da família revogada deveria receber 401, obtido %d %s", revoked.Code, revoked.Body.String())
	}
	if code, _ := decode(revoked)["code"].(string); code != "REFRESH_INVALID" {
		t.Fatalf("code do token revogado = %v, esperado REFRESH_INVALID", decode(revoked)["code"])
	}

	// Nada de auditoria/revogação fora da própria família, e exatamente uma
	// auditoria de reuso para o replay real.
	if audit := f.countReuseAudit(t, owner.TenantID); audit != 1 {
		t.Fatalf("esperava 1 auditoria refresh_reuse_detected; obtido %d", audit)
	}
	if total, revokedRows := f.countRefreshRows(t, owner.TenantID); revokedRows != total {
		t.Fatalf("família deveria estar toda revogada após o reuso: total=%d revogadas=%d", total, revokedRows)
	}
}
