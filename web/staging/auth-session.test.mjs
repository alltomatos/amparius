import { test } from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";
const require = createRequire(import.meta.url);
const { createAuthSession, REFRESH_TOKEN_KEY } = require("./auth-session.js");

// sessionStorage falso, isolado por teste, e um "localStorage" espião que
// nunca deve ser tocado (critério de aceite 4).
function fakeStorage() {
  const data = new Map();
  return {
    getItem: (key) => (data.has(key) ? data.get(key) : null),
    setItem: (key, value) => data.set(key, value),
    removeItem: (key) => data.delete(key),
    _data: data,
  };
}

function spyStorage() {
  const storage = fakeStorage();
  const calls = [];
  return {
    getItem: (k) => { calls.push(["getItem", k]); return storage.getItem(k); },
    setItem: (k, v) => { calls.push(["setItem", k, v]); return storage.setItem(k, v); },
    removeItem: (k) => { calls.push(["removeItem", k]); return storage.removeItem(k); },
    calls,
  };
}

function fakeClientAPI(overrides) {
  return Object.assign({
    login: async () => { throw new Error("login não mockado"); },
    refresh: async () => { throw new Error("refresh não mockado"); },
    logout: async () => ({}),
  }, overrides);
}

function fakeClock(startMs) {
  let value = startMs;
  return {
    now: () => value,
    advance: (ms) => { value += ms; },
  };
}

function fakeScheduler() {
  const pending = [];
  return {
    scheduleTimeout: (fn, ms) => { const handle = { fn, ms, cancelled: false }; pending.push(handle); return handle; },
    clearScheduledTimeout: (handle) => { handle.cancelled = true; },
    pending,
    // Dispara o próximo timer ainda não cancelado, simulando a passagem do
    // tempo sem esperar de verdade (relógio controlado, critério 6).
    fireNext: async () => {
      const handle = pending.shift();
      if (!handle || handle.cancelled) return;
      await handle.fn();
    },
  };
}

test("login bem-sucedido: accessToken só em memória, refreshToken só em sessionStorage, localStorage nunca tocado", async () => {
  const sessionStorageFake = fakeStorage();
  const localStorageSpy = spyStorage();
  const clientAPI = fakeClientAPI({
    login: async () => ({
      accessToken: "access-123",
      accessTokenExpiresIn: 600,
      refreshToken: "refresh-abc",
      refreshTokenExpiresIn: 2592000,
      tokenType: "Bearer",
      user: { id: "u1", roles: ["owner"], companyId: "c1" },
    }),
  });
  const session = createAuthSession({ clientAPI, storage: sessionStorageFake, now: () => 0 });

  const result = await session.login("dono@exemplo.test", "senha-forte");

  assert.equal(result.status, "authenticated");
  assert.equal(session.getAccessToken(), "access-123");
  assert.equal(sessionStorageFake.getItem(REFRESH_TOKEN_KEY), "refresh-abc");
  // Nunca usamos localStorage neste módulo: o espião não é nem referenciado.
  assert.deepEqual(localStorageSpy.calls, []);
  // accessToken nunca é escrito em sessionStorage, só o refreshToken.
  assert.equal(sessionStorageFake._data.size, 1);
  assert.ok(![...sessionStorageFake._data.values()].includes("access-123"));
});

test("logout limpa a sessão mesmo quando /v1/auth/logout responde 500", async () => {
  const storage = fakeStorage();
  const serverError = Object.assign(new Error("erro interno"), { code: "UNAVAILABLE", status: 500 });
  const clientAPI = fakeClientAPI({
    login: async () => ({ accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: {} }),
    logout: async () => { throw serverError; },
  });
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  await session.login("a@b.test", "senha");

  await session.logout();

  assert.equal(session.getAccessToken(), null);
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), null);
  assert.equal(session.isAuthenticated(), false);
});

test("logout limpa a sessão mesmo quando a rede falha (timeout/offline)", async () => {
  const storage = fakeStorage();
  const offlineError = Object.assign(new Error("sem rede"), { code: "OFFLINE", status: 0 });
  const clientAPI = fakeClientAPI({
    login: async () => ({ accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: {} }),
    logout: async () => { throw offlineError; },
  });
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  await session.login("a@b.test", "senha");

  await session.logout();

  assert.equal(session.getAccessToken(), null);
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), null);
});

test("renovação preventiva dispara antes da expiração do accessToken (relógio controlado)", async () => {
  const storage = fakeStorage();
  const clock = fakeClock(0);
  const scheduler = fakeScheduler();
  let refreshCalls = 0;
  const clientAPI = fakeClientAPI({
    login: async () => ({ accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: {} }),
    refresh: async () => {
      refreshCalls += 1;
      return { accessToken: "t2", accessTokenExpiresIn: 600, refreshToken: "r2", user: {} };
    },
  });
  const session = createAuthSession({
    clientAPI, storage, now: clock.now,
    scheduleTimeout: scheduler.scheduleTimeout,
    clearScheduledTimeout: scheduler.clearScheduledTimeout,
    refreshLeadMs: 2 * 60 * 1000,
  });

  await session.login("a@b.test", "senha");
  assert.equal(scheduler.pending.length, 1);
  assert.equal(scheduler.pending[0].ms, 8 * 60 * 1000); // TTL 10 min - 2 min de antecedência = minuto 8.

  clock.advance(8 * 60 * 1000);
  await scheduler.fireNext();

  assert.equal(refreshCalls, 1);
  assert.equal(session.getAccessToken(), "t2");
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), "r2");
});

test("falha de rede durante a renovação preventiva não desloga antes da próxima tentativa", async () => {
  const storage = fakeStorage();
  const clock = fakeClock(0);
  const scheduler = fakeScheduler();
  let refreshCalls = 0;
  const clientAPI = fakeClientAPI({
    login: async () => ({ accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: {} }),
    refresh: async () => {
      refreshCalls += 1;
      if (refreshCalls === 1) throw Object.assign(new Error("sem rede"), { code: "OFFLINE", status: 0 });
      return { accessToken: "t2", accessTokenExpiresIn: 600, refreshToken: "r2", user: {} };
    },
  });
  let expiredCalls = 0;
  const session = createAuthSession({
    clientAPI, storage, now: clock.now,
    scheduleTimeout: scheduler.scheduleTimeout,
    clearScheduledTimeout: scheduler.clearScheduledTimeout,
    onSessionExpired: () => { expiredCalls += 1; },
  });

  await session.login("a@b.test", "senha");
  clock.advance(8 * 60 * 1000);
  await scheduler.fireNext(); // 1ª tentativa falha por rede.

  assert.equal(refreshCalls, 1);
  assert.equal(expiredCalls, 0, "falha de rede não deve deslogar");
  assert.equal(session.getAccessToken(), "t1", "accessToken antigo continua válido até expirar de fato");
  assert.equal(scheduler.pending.length, 1, "uma nova tentativa foi agendada");

  await scheduler.fireNext(); // 2ª tentativa (próxima janela) funciona.
  assert.equal(refreshCalls, 2);
  assert.equal(session.getAccessToken(), "t2");
  assert.equal(expiredCalls, 0);
});

test("REFRESH_INVALID desloga e aciona onSessionExpired sem distinguir o motivo", async () => {
  const storage = fakeStorage();
  const clock = fakeClock(0);
  const scheduler = fakeScheduler();
  const clientAPI = fakeClientAPI({
    login: async () => ({ accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: {} }),
    refresh: async () => { throw Object.assign(new Error("refresh inválido"), { code: "REFRESH_INVALID", status: 401 }); },
  });
  const expiredReasons = [];
  const session = createAuthSession({
    clientAPI, storage, now: clock.now,
    scheduleTimeout: scheduler.scheduleTimeout,
    clearScheduledTimeout: scheduler.clearScheduledTimeout,
    onSessionExpired: (reason) => expiredReasons.push(reason),
  });

  await session.login("a@b.test", "senha");
  clock.advance(8 * 60 * 1000);
  await scheduler.fireNext();

  assert.equal(expiredReasons.length, 1);
  assert.equal(session.getAccessToken(), null);
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), null);
});

test("REFRESH_REUSE_DETECTED desloga e aciona onSessionExpired", async () => {
  const storage = fakeStorage();
  const clock = fakeClock(0);
  const scheduler = fakeScheduler();
  const clientAPI = fakeClientAPI({
    login: async () => ({ accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: {} }),
    refresh: async () => { throw Object.assign(new Error("reuso detectado"), { code: "REFRESH_REUSE_DETECTED", status: 401 }); },
  });
  const expiredReasons = [];
  const session = createAuthSession({
    clientAPI, storage, now: clock.now,
    scheduleTimeout: scheduler.scheduleTimeout,
    clearScheduledTimeout: scheduler.clearScheduledTimeout,
    onSessionExpired: (reason) => expiredReasons.push(reason),
  });

  await session.login("a@b.test", "senha");
  clock.advance(8 * 60 * 1000);
  await scheduler.fireNext();

  assert.deepEqual(expiredReasons, ["REFRESH_REUSE_DETECTED"]);
  assert.equal(session.isAuthenticated(), false);
});

// Correção de fluxo (decisão de Ronaldo, 29/11/2026), critérios (c)/(d):
// switchCompany troca a empresa ativa via /v1/auth/refresh com companyId,
// sem logout; em COMPANY_NOT_ALLOWED a sessão atual permanece intacta.
test("switchCompany bem-sucedido chama refresh com o companyId novo e substitui o par de tokens", async () => {
  const storage = fakeStorage();
  const refreshCalls = [];
  const clientAPI = fakeClientAPI({
    login: async () => ({ accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: { id: "u1", companyId: "c1" } }),
    refresh: async (token, companyId, idempotencyKey) => {
      refreshCalls.push({ token, companyId, idempotencyKey });
      return { accessToken: "t2", accessTokenExpiresIn: 600, refreshToken: "r2", user: { id: "u1", companyId: "c2" } };
    },
  });
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  await session.login("a@b.test", "senha");

  const result = await session.switchCompany("c2");

  assert.equal(refreshCalls.length, 1);
  assert.equal(refreshCalls[0].token, "r1");
  assert.equal(refreshCalls[0].companyId, "c2");
  assert.equal(session.getAccessToken(), "t2");
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), "r2");
  assert.equal(session.currentUser().companyId, "c2");
  assert.equal(result.user.companyId, "c2");
});

test("switchCompany com COMPANY_NOT_ALLOWED mantém a sessão (tokens/usuário) intacta", async () => {
  const storage = fakeStorage();
  const clientAPI = fakeClientAPI({
    login: async () => ({ accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: { id: "u1", companyId: "c1" } }),
    refresh: async () => { throw Object.assign(new Error("empresa não permitida"), { code: "COMPANY_NOT_ALLOWED", status: 403 }); },
  });
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  await session.login("a@b.test", "senha");

  await assert.rejects(() => session.switchCompany("c-estranha"), (err) => err.code === "COMPANY_NOT_ALLOWED");

  assert.equal(session.getAccessToken(), "t1", "accessToken da empresa atual não muda");
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), "r1", "refreshToken da empresa atual não é rotacionado/consumido");
  assert.equal(session.currentUser().companyId, "c1");
  assert.equal(session.isAuthenticated(), true, "sessão continua válida, sem logout");
});

test("switchCompany sem companyId é rejeitado sem chamar a rede", async () => {
  const storage = fakeStorage();
  let refreshCalls = 0;
  const clientAPI = fakeClientAPI({
    login: async () => ({ accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: {} }),
    refresh: async () => { refreshCalls += 1; throw new Error("não deveria ser chamado"); },
  });
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  await session.login("a@b.test", "senha");

  await assert.rejects(() => session.switchCompany(""), (err) => err.code === "VALIDATION_ERROR");
  assert.equal(refreshCalls, 0);
});

// P1.2: a troca de empresa NÃO pode herdar a renovação preventiva em voo. Se
// herdasse, voltaria a resposta SEM companyId e a UI ativaria a empresa antiga
// com ok:true. O teste fixa a ordem: espera a renovação, depois renova para o
// alvo, com o token já rotacionado.
test("troca de empresa não reaproveita refresh preventivo em voo (P1.2)", async () => {
  const storage = fakeStorage();
  const calls = [];
  let releasePreventive;
  const preventiveGate = new Promise((resolve) => {
    releasePreventive = resolve;
  });
  const clientAPI = fakeClientAPI({
    login: async () => ({
      accessToken: "t1",
      accessTokenExpiresIn: 600,
      refreshToken: "r1",
      user: { id: "u1", companyId: "c1" },
    }),
    refresh: async (token, companyId) => {
      calls.push({ token, companyId });
      if (calls.length === 1) {
        await preventiveGate;
        return {
          accessToken: "t2",
          accessTokenExpiresIn: 600,
          refreshToken: "r2",
          user: { id: "u1", companyId: "c1" },
        };
      }
      return {
        accessToken: "t3",
        accessTokenExpiresIn: 600,
        refreshToken: "r3",
        user: { id: "u1", companyId: "c2" },
      };
    },
  });
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  await session.login("a@b.test", "senha");

  const preventive = session.refreshNow(); // alvo null, fica em voo
  const switching = session.switchCompany("c2"); // alvo c2
  await new Promise((resolve) => setTimeout(resolve, 0));

  // A troca não dispara uma segunda chamada em paralelo com o mesmo token
  // (o servidor rotaciona e a segunda seria REFRESH_REUSE_DETECTED).
  assert.deepEqual(calls, [{ token: "r1", companyId: null }]);

  releasePreventive();
  await preventive;
  const result = await switching;

  assert.equal(calls.length, 2);
  assert.equal(calls[1].companyId, "c2", "a troca renova para o alvo, nunca sem companyId");
  assert.equal(calls[1].token, "r2", "usa o token já rotacionado pela renovação anterior");
  assert.equal(result.user.companyId, "c2");
  assert.equal(session.currentUser().companyId, "c2");
  assert.equal(session.getAccessToken(), "t3");
});

test("duas renovações para o MESMO alvo compartilham uma chamada (sem refresh duplo)", async () => {
  const storage = fakeStorage();
  let refreshCalls = 0;
  const clientAPI = fakeClientAPI({
    login: async () => ({ accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: {} }),
    refresh: async () => {
      refreshCalls += 1;
      await new Promise((resolve) => setTimeout(resolve, 0));
      return { accessToken: "t2", accessTokenExpiresIn: 600, refreshToken: "r2", user: {} };
    },
  });
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  await session.login("a@b.test", "senha");

  const [first, second] = await Promise.all([session.refreshNow(), session.refreshNow()]);

  assert.equal(refreshCalls, 1);
  assert.equal(first.accessToken, "t2");
  assert.equal(second.accessToken, "t2");
});

test("login com company_selection_required não cria sessão nem grava refreshToken", async () => {
  const storage = fakeStorage();
  const clientAPI = fakeClientAPI({
    login: async () => ({ status: "company_selection_required", companies: [{ id: "c1", legalName: "Empresa 1" }] }),
  });
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });

  const result = await session.login("a@b.test", "senha");

  assert.equal(result.status, "company_selection_required");
  assert.deepEqual(result.companies, [{ id: "c1", legalName: "Empresa 1" }]);
  assert.equal(session.getAccessToken(), null);
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), null);
});
test("renovacao preventiva com 429 espera Retry-After sem limpar a sessao", async () => {
  const scheduler = fakeScheduler();
  const storage = fakeStorage();
  const session = createAuthSession({
    clientAPI: fakeClientAPI({
      login: async () => ({ accessToken: "active", accessTokenExpiresIn: 600, refreshToken: "refresh", user: { id: "user" } }),
      refresh: async () => { throw Object.assign(new Error("rate limited"), { status: 429, retryAfter: 45 }); },
    }),
    storage, now: () => 0,
    scheduleTimeout: scheduler.scheduleTimeout,
    clearScheduledTimeout: scheduler.clearScheduledTimeout,
  });
  await session.login({});
  await scheduler.fireNext();
  assert.equal(session.getAccessToken(), "active");
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), "refresh");
  assert.equal(scheduler.pending.at(-1).ms, 45000);
});

// SHjZNXBg: switchCompany em voo + logout não pode reaplicar tokens após o
// logout. Teste de corrida determinístico (gate na resposta do refresh, sem
// depender de timing real).
test("switchCompany em voo resolvido depois do logout nunca reaplica tokens (SHjZNXBg)", async () => {
  const storage = fakeStorage();
  const logoutCalls = [];
  let releaseSwitch;
  const switchGate = new Promise((resolve) => { releaseSwitch = resolve; });
  const clientAPI = fakeClientAPI({
    login: async () => ({
      accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1",
      user: { id: "u1", companyId: "c1" },
    }),
    refresh: async (token, companyId) => {
      await switchGate;
      return { accessToken: "t2", accessTokenExpiresIn: 600, refreshToken: "r2", user: { id: "u1", companyId: "c2" } };
    },
    logout: async (...args) => { logoutCalls.push(args); return {}; },
  });
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  await session.login("a@b.test", "senha");

  const switching = session.switchCompany("c2"); // refresh fica preso no gate
  const logoutDone = session.logout(); // encerra a sessão local ANTES do refresh responder
  await logoutDone;

  // A sessão local já está encerrada antes do refresh em voo responder.
  assert.equal(session.getAccessToken(), null, "logout já limpou o accessToken");
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), null, "logout já limpou o refreshToken");
  assert.equal(session.isAuthenticated(), false);

  releaseSwitch(); // só agora o refresh da troca responde, depois do logout
  await assert.rejects(() => switching, (err) => err.code === "SESSION_CLOSED");

  // O resultado tardio da troca (t2/r2/c2) nunca é reaplicado: nem token, nem
  // usuário, nem sessão "ressuscitada".
  assert.equal(session.getAccessToken(), null, "tokens da troca tardia nunca são aplicados após o logout");
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), null);
  assert.equal(session.isAuthenticated(), false);
  assert.equal(session.currentUser(), null);
  assert.equal(logoutCalls.length, 1, "logout chamou /v1/auth/logout normalmente, sem esperar a troca");
});

// Parecer do Analista em 9e1bc2d (docs/qa/web-switch-logout-race-9e1bc2d-parecer.md,
// item 1): logout() não zerava refreshInFlight. Um refresh do usuário B (ex.
// renovação preventiva, mesmo alvo null) logo após o logout de A reaproveitava
// a promise em voo de A em doRefresh() e herdava o SESSION_CLOSED dela, em vez
// de disparar uma chamada nova para B.
test("refresh de B após logout de A com refresh em voo faz chamada nova e aplica (SHjZNXBg item 1)", async () => {
  const storage = fakeStorage();
  const refreshCalls = [];
  let releaseA;
  const gateA = new Promise((resolve) => { releaseA = resolve; });
  const clientAPI = fakeClientAPI({
    login: async (email) => ({
      accessToken: email === "a@b.test" ? "ta1" : "tb1",
      accessTokenExpiresIn: 600,
      refreshToken: email === "a@b.test" ? "ra1" : "rb1",
      user: { id: email, companyId: "c1" },
    }),
    refresh: async (token, companyId) => {
      refreshCalls.push({ token, companyId });
      if (token === "ra1") {
        await gateA; // renovação de A fica presa em voo
        return { accessToken: "ta2", accessTokenExpiresIn: 600, refreshToken: "ra2", user: { id: "a@b.test", companyId: "c1" } };
      }
      return { accessToken: "tb2", accessTokenExpiresIn: 600, refreshToken: "rb2", user: { id: "b@b.test", companyId: "c1" } };
    },
  });
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  await session.login("a@b.test", "senha");

  const preventiveA = session.refreshNow(); // alvo null, preso no gateA
  await session.logout(); // encerra A; refreshInFlight precisa ser zerado aqui

  await session.login("b@b.test", "senha"); // login direto, não passa por doRefresh

  // refreshNow de B não pode herdar a promise de A (mesmo alvo null): tem de
  // disparar uma segunda chamada de refresh, com o refreshToken de B.
  const refreshB = session.refreshNow();
  assert.equal(refreshCalls.length, 2, "refreshNow de B fez uma chamada nova, não reaproveitou a de A");
  assert.equal(refreshCalls[1].token, "rb1");

  const resultB = await refreshB;
  assert.equal(resultB.user.companyId, "c1");
  assert.equal(session.getAccessToken(), "tb2", "resultado de B foi aplicado normalmente");
  assert.equal(session.currentUser().id, "b@b.test");

  releaseA(); // A responde tarde; já não há nada em voo que a reaproveite
  await preventiveA.catch(() => {}); // só dreno a promise de A (SESSION_CLOSED esperado)
  assert.equal(session.getAccessToken(), "tb2", "resposta tardia de A não altera a sessão de B");
});

// V63XI50g: 401 no app usa o MESMO encerramento local do Sair (epoch++ e
// storage limpo antes da rede) e notifica onSessionExpired uma única vez.
test("expire encerra a sessão uma única vez, limpa tokens/storage e notifica uma vez", async () => {
  const storage = fakeStorage();
  const logoutCalls = [];
  const reasons = [];
  const clientAPI = fakeClientAPI({
    login: async () => ({ accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: { id: "u1" } }),
    logout: async (...args) => { logoutCalls.push(args); return {}; },
  });
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  session.setOnSessionExpired((reason) => reasons.push(reason));
  await session.login("a@b.test", "senha");

  assert.equal(session.expire("UNAUTHORIZED"), true);
  // A sessão local já está encerrada: um segundo 401 não notifica de novo.
  assert.equal(session.expire("UNAUTHORIZED"), false);

  assert.deepEqual(reasons, ["UNAUTHORIZED"]);
  assert.equal(logoutCalls.length, 1, "logout chamado uma vez, sem duplicar a rede");
  assert.equal(session.getAccessToken(), null);
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), null);
  assert.equal(session.isAuthenticated(), false);
});

test("expire sem sessão aberta não notifica nem chama logout", async () => {
  let logoutCalls = 0;
  const reasons = [];
  const session = createAuthSession({
    clientAPI: fakeClientAPI({ logout: async () => { logoutCalls += 1; return {}; } }),
    storage: fakeStorage(),
    now: () => 0,
  });
  session.setOnSessionExpired((reason) => reasons.push(reason));

  assert.equal(session.expire("UNAUTHORIZED"), false);
  assert.deepEqual(reasons, []);
  assert.equal(logoutCalls, 0);
});

// V63XI50g/epoch: expiração (401) com refresh ou troca em voo. O resultado
// tardio da renovação pertence à geração encerrada e nunca reaplica tokens.
test("expiração com troca em voo: token tardio nunca é reaplicado e a troca recebe SESSION_CLOSED", async () => {
  const storage = fakeStorage();
  let releaseSwitch;
  const switchGate = new Promise((resolve) => { releaseSwitch = resolve; });
  const clientAPI = fakeClientAPI({
    login: async () => ({ accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: { id: "u1", companyId: "c1" } }),
    refresh: async () => {
      await switchGate;
      return { accessToken: "t2", accessTokenExpiresIn: 600, refreshToken: "r2", user: { id: "u1", companyId: "c2" } };
    },
  });
  const reasons = [];
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  session.setOnSessionExpired((reason) => reasons.push(reason));
  await session.login("a@b.test", "senha");

  const switching = session.switchCompany("c2"); // refresh preso no gate
  assert.equal(session.expire("UNAUTHORIZED"), true); // 401 chega antes da troca
  releaseSwitch();
  await assert.rejects(() => switching, (err) => err.code === "SESSION_CLOSED");

  assert.equal(session.getAccessToken(), null, "accessToken tardio nunca aplicado");
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), null, "refreshToken tardio nunca gravado");
  assert.equal(session.currentUser(), null);
  assert.equal(session.isAuthenticated(), false);
  assert.deepEqual(reasons, ["UNAUTHORIZED"], "uma única notificação de expiração");
});

// P3 (parecer 98185c0, item 3 dos resíduos): doRefresh sem refreshToken
// distingue logout concorrente (epoch mudou -> SESSION_CLOSED) de sessão nunca
// aberta (epoch igual -> REFRESH_INVALID).
test("P3: sem refreshToken, epoch mudado vira SESSION_CLOSED; sem mudança segue REFRESH_INVALID", async () => {
  const semSessao = createAuthSession({ clientAPI: fakeClientAPI({}), storage: fakeStorage(), now: () => 0 });
  await assert.rejects(() => semSessao.refreshNow(), (err) => err.code === "REFRESH_INVALID");

  const storage = fakeStorage();
  let releasePreventive;
  const preventiveGate = new Promise((resolve) => { releasePreventive = resolve; });
  const clientAPI = fakeClientAPI({
    login: async () => ({ accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: { id: "u1", companyId: "c1" } }),
    refresh: async () => {
      await preventiveGate;
      return { accessToken: "t2", accessTokenExpiresIn: 600, refreshToken: "r2", user: { id: "u1", companyId: "c1" } };
    },
  });
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  await session.login("a@b.test", "senha");

  const preventive = session.refreshNow(); // alvo null, fica em voo
  const queuedSwitch = session.switchCompany("c2"); // enfileira atrás do refresh
  await session.logout(); // epoch++ e storage limpo enquanto os dois esperam
  releasePreventive();
  await preventive.catch(() => {});
  await assert.rejects(() => queuedSwitch, (err) => err.code === "SESSION_CLOSED");
});

// P2 (parecer do PR #224): a falha do refresh preventivo de A não pode
// derrubar a sessão de B quando o epoch já virou (logout + login na mesma aba).
test("falha do refresh preventivo de A depois do login de B não derruba B (P2)", async () => {
  const storage = fakeStorage();
  let releaseA;
  const gateA = new Promise((resolve) => { releaseA = resolve; });
  const refreshCalls = [];
  const clientAPI = fakeClientAPI({
    login: async (email) => ({
      accessToken: email === "a@b.test" ? "ta" : "tb",
      accessTokenExpiresIn: 600,
      refreshToken: email === "a@b.test" ? "ra" : "rb",
      user: { id: email },
    }),
    refresh: async (token) => {
      refreshCalls.push(token);
      await gateA;
      throw Object.assign(new Error("refresh inválido"), { code: "REFRESH_INVALID", status: 401 });
    },
  });
  const reasons = [];
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  session.setOnSessionExpired((reason) => reasons.push(reason));

  await session.login("a@b.test", "senha");
  const preventive = session._preventiveRefresh(); // renovação de A presa no gate
  await new Promise((resolve) => setTimeout(resolve, 0));

  await session.logout(); // A sai
  await session.login("b@b.test", "senha"); // B entra na mesma aba

  releaseA(); // só agora o refresh de A falha
  await preventive;

  assert.deepEqual(refreshCalls, ["ra"], "só a renovação de A foi disparada");
  assert.equal(session.getAccessToken(), "tb", "B continua autenticado");
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), "rb", "refreshToken de B preservado");
  assert.equal(session.isAuthenticated(), true);
  assert.deepEqual(reasons, [], "falha de A não notifica expiração na sessão de B");
});

// Controle positivo do P2: com o epoch inalterado, a falha continua encerrando
// e notificando uma única vez (o guard não silenciou o caminho normal).
test("falha do refresh preventivo no mesmo epoch ainda encerra e notifica uma vez", async () => {
  const storage = fakeStorage();
  let refreshCalls = 0;
  const clientAPI = fakeClientAPI({
    login: async () => ({ accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: { id: "u1" } }),
    refresh: async () => {
      refreshCalls += 1;
      throw Object.assign(new Error("refresh inválido"), { code: "REFRESH_INVALID", status: 401 });
    },
    logout: async () => ({}),
  });
  const reasons = [];
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  session.setOnSessionExpired((reason) => reasons.push(reason));
  await session.login("a@b.test", "senha");

  await session._preventiveRefresh();

  assert.equal(refreshCalls, 1);
  assert.deepEqual(reasons, ["REFRESH_INVALID"]);
  assert.equal(session.getAccessToken(), null);
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), null);
});

// Cleanup do handler: o componente autenticado registra e desmonta; o
// cancelamento devolvido por setOnSessionExpired precisa desligá-lo.
test("setOnSessionExpired devolve cancelamento e o handler removido não é chamado", async () => {
  const session = createAuthSession({
    clientAPI: fakeClientAPI({
      login: async () => ({ accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: {} }),
      logout: async () => ({}),
    }),
    storage: fakeStorage(),
    now: () => 0,
  });
  await session.login("a@b.test", "senha");

  const calls = [];
  const off = session.setOnSessionExpired(() => calls.push("montado"));
  off(); // desmontou

  assert.equal(session.expire("UNAUTHORIZED"), true);
  assert.deepEqual(calls, [], "handler cancelado não é chamado");
});

// 9qdVmH9Q: uma troca enfileirada atras de um refresh em voo pertence a sessao
// que a pediu. Se logout de A + login de B acontecem antes de ela acordar, ela
// nao pode usar o token de B nem trocar a empresa de B.
test("troca enfileirada apos logout/login nao troca a empresa da sessao B (9qdVmH9Q)", async () => {
  const storage = fakeStorage();
  let releaseA;
  const gateA = new Promise((resolve) => { releaseA = resolve; });
  const refreshCalls = [];
  const clientAPI = fakeClientAPI({
    login: async (email) => ({
      accessToken: email === "a" ? "ta" : "tb",
      accessTokenExpiresIn: 600,
      refreshToken: email === "a" ? "ra" : "rb",
      user: { id: email, companyId: email === "a" ? "ca" : "cb" },
    }),
    refresh: async (token, companyId) => {
      refreshCalls.push({ token, companyId });
      if (refreshCalls.length === 1) {
        await gateA;
        return { accessToken: "ta2", accessTokenExpiresIn: 600, refreshToken: "ra2", user: { id: "a", companyId: "c1" } };
      }
      return { accessToken: "tX", accessTokenExpiresIn: 600, refreshToken: "rX", user: { id: "b", companyId } };
    },
    logout: async () => ({}),
  });
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  await session.login("a", "senha");

  const first = session.switchCompany("c1");   // refresh fica preso no gate
  const queued = session.switchCompany("c2");  // enfileirada atras da primeira
  await session.logout();                      // epoch++
  await session.login("b", "senha");           // B assume a sessao
  releaseA();

  await assert.rejects(() => first, (err) => err.code === "SESSION_CLOSED");
  await assert.rejects(() => queued, (err) => err.code === "SESSION_CLOSED");
  assert.equal(session.currentUser().companyId, "cb", "a troca de A nao pode mudar a empresa de B");
  assert.equal(session.getAccessToken(), "tb");
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), "rb");
  assert.equal(refreshCalls.length, 1, "a troca enfileirada nao chama refresh com o token de B");
});

test("troca enfileirada na mesma sessao continua aplicando a empresa pedida", async () => {
  const storage = fakeStorage();
  let releaseA;
  const gateA = new Promise((resolve) => { releaseA = resolve; });
  const refreshCalls = [];
  const clientAPI = fakeClientAPI({
    login: async (email) => ({ accessToken: "ta", accessTokenExpiresIn: 600, refreshToken: "ra", user: { id: email, companyId: "ca" } }),
    refresh: async (token, companyId) => {
      refreshCalls.push({ token, companyId });
      if (refreshCalls.length === 1) {
        await gateA;
        return { accessToken: "ta2", accessTokenExpiresIn: 600, refreshToken: "ra2", user: { id: "a", companyId: "ca" } };
      }
      return { accessToken: "ta3", accessTokenExpiresIn: 600, refreshToken: "ra3", user: { id: "a", companyId } };
    },
  });
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  await session.login("a", "senha");

  const first = session.switchCompany("c1");
  const queued = session.switchCompany("c2");
  releaseA();

  await first;
  await queued;
  assert.equal(refreshCalls.length, 2);
  assert.equal(refreshCalls[1].token, "ra2", "a segunda troca usa o token rotacionado pela primeira");
  assert.equal(refreshCalls[1].companyId, "c2");
  assert.equal(session.currentUser().companyId, "c2");
});

// MdSXMd9j: cobertura permanente da fila atras de refreshNow e do refresh
// preventivo, com logout/login de B no meio. Sem a guarda de epoch em doRefresh,
// a troca de A acorda com o token de B e muda a empresa de B.
test("MdSXMd9j: troca enfileirada atras de refreshNow nao age na sessao B", async () => {
  const storage = fakeStorage();
  let releaseA;
  const gateA = new Promise((resolve) => { releaseA = resolve; });
  const refreshCalls = [];
  const clientAPI = fakeClientAPI({
    login: async (email) => ({
      accessToken: email === "a" ? "ta" : "tb",
      accessTokenExpiresIn: 600,
      refreshToken: email === "a" ? "ra" : "rb",
      user: { id: email, companyId: email === "a" ? "ca" : "cb" },
    }),
    refresh: async (token, companyId) => {
      refreshCalls.push({ token, companyId });
      if (refreshCalls.length === 1) {
        await gateA;
        return { accessToken: "ta2", accessTokenExpiresIn: 600, refreshToken: "ra2", user: { id: "a", companyId: "ca" } };
      }
      return { accessToken: "tX", accessTokenExpiresIn: 600, refreshToken: "rX", user: { id: "b", companyId } };
    },
    logout: async () => ({}),
  });
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  await session.login("a", "senha");

  const refreshing = session.refreshNow();       // alvo null, preso no gate
  const queued = session.switchCompany("c2");    // enfileirada atras do refreshNow
  await session.logout();
  await session.login("b", "senha");
  releaseA();

  await assert.rejects(() => refreshing, (err) => err.code === "SESSION_CLOSED");
  await assert.rejects(() => queued, (err) => err.code === "SESSION_CLOSED");
  assert.equal(session.currentUser().companyId, "cb", "a troca de A nao muda a empresa de B");
  assert.equal(session.getAccessToken(), "tb");
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), "rb");
  assert.deepEqual(refreshCalls, [{ token: "ra", companyId: null }], "nenhum refresh com o token de B");
});

test("MdSXMd9j: troca enfileirada atras do refresh preventivo nao age na sessao B", async () => {
  const storage = fakeStorage();
  const clock = fakeClock(0);
  const scheduler = fakeScheduler();
  let releaseA;
  const gateA = new Promise((resolve) => { releaseA = resolve; });
  const refreshCalls = [];
  const clientAPI = fakeClientAPI({
    login: async (email) => ({
      accessToken: email === "a" ? "ta" : "tb",
      accessTokenExpiresIn: 600,
      refreshToken: email === "a" ? "ra" : "rb",
      user: { id: email, companyId: email === "a" ? "ca" : "cb" },
    }),
    refresh: async (token, companyId) => {
      refreshCalls.push({ token, companyId });
      if (refreshCalls.length === 1) {
        await gateA;
        return { accessToken: "ta2", accessTokenExpiresIn: 600, refreshToken: "ra2", user: { id: "a", companyId: "ca" } };
      }
      return { accessToken: "tX", accessTokenExpiresIn: 600, refreshToken: "rX", user: { id: "b", companyId } };
    },
    logout: async () => ({}),
  });
  const session = createAuthSession({
    clientAPI, storage, now: clock.now,
    scheduleTimeout: scheduler.scheduleTimeout,
    clearScheduledTimeout: scheduler.clearScheduledTimeout,
  });
  await session.login("a", "senha");
  clock.advance(8 * 60 * 1000);

  const preventive = scheduler.fireNext();     // refresh preventivo de A preso
  const queued = session.switchCompany("c2");  // enfileirada atras dele
  await session.logout();
  await session.login("b", "senha");
  releaseA();
  await preventive;

  await assert.rejects(() => queued, (err) => err.code === "SESSION_CLOSED");
  assert.equal(session.currentUser().companyId, "cb", "a troca de A nao muda a empresa de B");
  assert.equal(session.getAccessToken(), "tb");
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), "rb");
  assert.deepEqual(refreshCalls, [{ token: "ra", companyId: null }], "nenhum refresh com o token de B");
});

test("MdSXMd9j: fila normal atras de refreshNow usa o token rotacionado", async () => {
  const storage = fakeStorage();
  let releaseA;
  const gateA = new Promise((resolve) => { releaseA = resolve; });
  const refreshCalls = [];
  const clientAPI = fakeClientAPI({
    login: async () => ({ accessToken: "ta", accessTokenExpiresIn: 600, refreshToken: "ra", user: { id: "a", companyId: "ca" } }),
    refresh: async (token, companyId) => {
      refreshCalls.push({ token, companyId });
      if (refreshCalls.length === 1) {
        await gateA;
        return { accessToken: "ta2", accessTokenExpiresIn: 600, refreshToken: "ra2", user: { id: "a", companyId: "ca" } };
      }
      return { accessToken: "ta3", accessTokenExpiresIn: 600, refreshToken: "ra3", user: { id: "a", companyId } };
    },
  });
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  await session.login("a", "senha");

  const refreshing = session.refreshNow();
  const queued = session.switchCompany("c2");
  releaseA();
  await refreshing;
  await queued;

  assert.equal(refreshCalls.length, 2);
  assert.equal(refreshCalls[1].token, "ra2", "a troca usa o token rotacionado pelo refreshNow");
  assert.equal(refreshCalls[1].companyId, "c2");
  assert.equal(session.currentUser().companyId, "c2");
});

// ZtQVdjzi: 401 de autenticacao (senha errada, ativacao, refresh/logout) nao
// passa pelo hook de 401 de modulo; nao encerra nem notifica sessao expirada.
test("login com 401 de credenciais nao aciona onSessionExpired e nao autentica", async () => {
  const reasons = [];
  const clientAPI = fakeClientAPI({
    login: async () => { throw Object.assign(new Error("credenciais invalidas"), { status: 401, code: "AUTHENTICATION_REQUIRED" }); },
  });
  const session = createAuthSession({ clientAPI, storage: fakeStorage(), now: () => 0 });
  const off = session.setOnSessionExpired((reason) => reasons.push(reason));
  await assert.rejects(() => session.login("a@b.test", "errada"), (err) => err.status === 401);
  assert.deepEqual(reasons, []);
  assert.equal(session.isAuthenticated(), false);
  off();
});

// ZtQVdjzi / parecer #241 P3: ativacao e logout com 401 no nivel de sessao nao
// podem acionar a expiracao (so refresh invalido expira).
test("401 de ativacao e de logout nao aciona onSessionExpired", async () => {
  const reasons = [];
  const clientAPI = fakeClientAPI({
    login: async () => ({ accessToken: "ta", accessTokenExpiresIn: 600, refreshToken: "ra", user: { id: "a" } }),
    completeActivation: async () => { throw Object.assign(new Error("401"), { status: 401, code: "AUTHENTICATION_REQUIRED" }); },
    logout: async () => { throw Object.assign(new Error("401"), { status: 401, code: "AUTHENTICATION_REQUIRED" }); },
  });
  const session = createAuthSession({ clientAPI, storage: fakeStorage(), now: () => 0 });
  const off = session.setOnSessionExpired((reason) => reasons.push(reason));

  await assert.rejects(() => session.completeActivation("token", "senha"), (err) => err.status === 401);
  await session.login("a@b.test", "senha");
  await session.logout(); // logout engole o 401 da rede
  assert.deepEqual(reasons, []);
  assert.equal(session.isAuthenticated(), false);
  off();
});

// hPHaplP7: REFRESH_INVALID/REUSE na troca de empresa encerra a sessao local
// (mesmo expire da expiracao), com guarda de epoch para nao derrubar a sessao
// de B por uma recusa tardia de A.
for (const code of ["REFRESH_INVALID", "REFRESH_REUSE_DETECTED"]) {
  test(`troca de empresa com ${code} encerra a sessao e notifica uma vez`, async () => {
    const reasons = [];
    const clientAPI = fakeClientAPI({
      login: async () => ({ accessToken: "ta", accessTokenExpiresIn: 600, refreshToken: "ra", user: { id: "a", companyId: "ca" } }),
      refresh: async () => { throw Object.assign(new Error(code), { code, status: 401 }); },
      logout: async () => ({}),
    });
    const session = createAuthSession({ clientAPI, storage: fakeStorage(), now: () => 0 });
    session.setOnSessionExpired((reason) => reasons.push(reason));
    await session.login("a@b.test", "senha");

    await assert.rejects(() => session.switchCompany("c2"), (err) => err.code === "SESSION_CLOSED");
    assert.deepEqual(reasons, [code]);
    assert.equal(session.isAuthenticated(), false);
    assert.equal(session.getAccessToken(), null);
    assert.equal(session.currentUser(), null);
  });
}

test("recusa REFRESH_INVALID de A depois do login de B nao derruba B (hPHaplP7)", async () => {
  const storage = fakeStorage();
  let releaseA;
  const gateA = new Promise((resolve) => { releaseA = resolve; });
  const refreshCalls = [];
  const reasons = [];
  const clientAPI = fakeClientAPI({
    login: async (email) => ({
      accessToken: email === "a" ? "ta" : "tb",
      accessTokenExpiresIn: 600,
      refreshToken: email === "a" ? "ra" : "rb",
      user: { id: email, companyId: email === "a" ? "ca" : "cb" },
    }),
    refresh: async (token) => {
      refreshCalls.push(token);
      await gateA;
      throw Object.assign(new Error("refresh invalido"), { code: "REFRESH_INVALID", status: 401 });
    },
    logout: async () => ({}),
  });
  const session = createAuthSession({ clientAPI, storage, now: () => 0 });
  session.setOnSessionExpired((reason) => reasons.push(reason));
  await session.login("a", "senha");

  const switching = session.switchCompany("c2"); // refresh de A preso no gate
  await session.logout();
  await session.login("b", "senha"); // B assume a mesma aba
  releaseA();

  await assert.rejects(() => switching, (err) => err.code === "SESSION_CLOSED");
  assert.deepEqual(refreshCalls, ["ra"], "so a renovacao de A foi chamada");
  assert.equal(session.getAccessToken(), "tb", "B continua autenticado");
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), "rb");
  assert.equal(session.currentUser().companyId, "cb");
  assert.deepEqual(reasons, [], "recusa de A nao notifica expiracao na sessao de B");
});
