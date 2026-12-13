/* Ciclo de sessão do login do emissor próprio de tenant (AUTH-01D.1).
 *
 * docs/design/auth-01d-telas-login.md §3 (ciclo) e §3.2 (armazenamento):
 *
 *   - accessToken  -> só em memória (variável deste módulo). Nunca é
 *                     serializado, nunca vai para localStorage/sessionStorage.
 *   - refreshToken -> só em sessionStorage (nunca localStorage). Some ao
 *                     fechar a aba, igual ao accessToken em memória.
 *
 * Renovação preventiva: agenda um refresh antes do accessToken expirar
 * (minuto 8 de 10 por padrão, configurável). Falha de rede durante a
 * renovação preventiva NÃO desloga — tenta de novo na próxima janela.
 * REFRESH_INVALID/REFRESH_REUSE_DETECTED deslogam e notificam
 * `onSessionExpired` (tela de sessão expirada, §1.7), sem distinguir os dois
 * motivos no texto exibido ao usuário (anti-enumeração). Vale também para a
 * troca de empresa (switchCompany), que usa o mesmo refresh com companyId.
 */
(function (root, factory) {
  const api = factory();
  if (typeof module === "object" && module.exports) {
    module.exports = api;
  }
  if (root) {
    root.AmpariusAuthSession = api;
  }
})(typeof self !== "undefined" ? self : (typeof globalThis !== "undefined" ? globalThis : this), function () {
  "use strict";

  const REFRESH_TOKEN_KEY = "amparius.auth.refreshToken";
  const AUTH_CHANNEL = "amparius.auth.session.v1";
  const AUTH_SIGNAL_KEY = AUTH_CHANNEL + ".signal";
  const REFRESH_RACE_WAIT_MS = 3000;

  const DEFAULT_REFRESH_LEAD_MS = 2 * 60 * 1000; // renova no minuto 8 de um TTL de 10 min.

  function memoryStorage() {
    const data = new Map();
    return {
      getItem: (key) => (data.has(key) ? data.get(key) : null),
      setItem: (key, value) => data.set(key, value),
      removeItem: (key) => data.delete(key),
    };
  }

  function randomToken() {
    if (typeof crypto !== "undefined" && crypto.getRandomValues) {
      const bytes = crypto.getRandomValues(new Uint8Array(16));
      return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
    }
    return "idk-" + Math.random().toString(36).slice(2) + Date.now().toString(36);
  }

  function createAuthSession(options) {
    options = options || {};
    const api = options.clientAPI;
    if (!api || typeof api.login !== "function") {
      throw new Error("createAuthSession requer options.clientAPI com login/refresh/logout (client-api.js).");
    }
    const storage = options.storage
      || (typeof sessionStorage !== "undefined" ? sessionStorage : memoryStorage());
    const now = options.now || (() => Date.now());
    const scheduleTimeout = options.scheduleTimeout || ((fn, ms) => {
      const handle = setTimeout(fn, ms);
      // Em Node (testes), evita que o timer de renovação preventiva mantenha
      // o processo vivo até disparar; em navegador, setTimeout não tem
      // unref, então este é um no-op ali.
      if (handle && typeof handle.unref === "function") handle.unref();
      return handle;
    });
    const clearScheduledTimeout = options.clearScheduledTimeout || ((handle) => clearTimeout(handle));
    let onSessionExpired = typeof options.onSessionExpired === "function"
      ? options.onSessionExpired
      : function () {};

    // O componente autenticado troca o handler ao montar/desmontar; o
    // encerramento local continua aqui (epoch++ e storage limpo antes da rede).
    // Devolve o cancelamento para o efeito que registrou.
    function setOnSessionExpired(handler) {
      const previous = onSessionExpired;
      onSessionExpired = typeof handler === "function" ? handler : function () {};
      return function () {
        onSessionExpired = previous;
      };
    }
    const refreshLeadMs = options.refreshLeadMs != null ? options.refreshLeadMs : DEFAULT_REFRESH_LEAD_MS;

    let accessToken = null; // em memória, nunca persistido.
    let accessTokenExpiresAt = 0;
    let user = null;
    let refreshTimerHandle = null;
    // Renovação em voo, com o ALVO dela: { target, promise }. `target` é o
    // companyId (ou null na renovação preventiva). Reaproveitar a promise só
    // vale para o mesmo alvo — ver doRefresh.
    let refreshInFlight = null;
    let lastRefreshIdempotencyKey = { forToken: null, key: null };
    // Geração da sessão local (cartão SHjZNXBg): logout() avança antes de
    // encerrarSessaoLocal. Uma renovação (preventiva ou switchCompany) que já
    // estava em voo nunca aplica o resultado numa geração diferente da sua —
    // sem isto, um switchTo em voo que termina depois do logout reaplicaria
    // tokens/usuário na sessão já encerrada.
    let epoch = 0;
    let waitForPeer = null;
    let onPeerSession = null;
    let peerRequest;
    let acceptPeer;
    let peerLogout = false;
    const browser = typeof window !== "undefined" ? window : null;
    let channel = null;
    try {
      if (browser?.BroadcastChannel) channel = new browser.BroadcastChannel(AUTH_CHANNEL);
    } catch {
      // Storage events continuam disponíveis quando o canal é bloqueado.
    }

    function restoreFromPeer() {
      if (!channel) return "anonymous";
      return peerRequest ??= new Promise((resolve) => {
        const requestId = randomToken();
        const timer = scheduleTimeout(() => finish("anonymous"), 300);
        function finish(outcome) {
          clearScheduledTimeout(timer);
          acceptPeer = null;
          resolve(outcome);
        }
        acceptPeer = { requestId, finish };
        channel.postMessage({ type: "session-request", requestId });
      });
    }

    function publish(type, previousToken) {
      if (channel) {
        channel.postMessage(type === "logout" ? { type, reason: "logout" } : {
          type, previousToken, session: currentSession(), expiresAt: accessTokenExpiresAt,
        });
        if (type !== "logout") return;
      }
      try {
        browser?.localStorage.setItem(AUTH_SIGNAL_KEY, type + ":" + randomToken());
      } catch {
        // O navegador pode bloquear storage. A sessão local segue normalmente.
      }
    }

    function endLocalSession() {
      acceptPeer?.finish("anonymous");
      peerLogout = false;
      epoch += 1;
      refreshInFlight = null;
      lastRefreshIdempotencyKey = { forToken: null, key: null };
      clearSession();
      waitForPeer?.();
    }

    function receive({ type, previousToken, session, expiresAt, requestId, reason } = {}) {
      if (type === "session-request") {
        if (requestId && isAuthenticated() && hasRefreshToken()) {
          channel.postMessage({ type: "session-response", requestId,
            session: currentSession(), expiresAt: accessTokenExpiresAt });
        }
        return;
      }
      if (type === "session-response") {
        if (!acceptPeer || requestId !== acceptPeer.requestId || getRefreshToken()
            || !session?.accessToken || !session.refreshToken || !(expiresAt > now())) return;
        applySession(session, expiresAt, true);
        acceptPeer.finish("authenticated");
        return;
      }
      if (type === "logout") {
        const hadSession = !!(accessToken || getRefreshToken());
        endLocalSession();
        peerLogout = hadSession && reason === "logout";
        onPeerSession?.();
        return;
      }
      if (type !== "login" && (type !== "refresh" || !previousToken || previousToken !== getRefreshToken())) return;
      if (!session?.accessToken || !session.refreshToken || !(expiresAt > now())) return;

      const scopeChanged = type === "login" || user?.companyId !== session.user?.companyId;
      if (type === "login") endLocalSession();
      applySession(session, expiresAt, true);
      waitForPeer?.();
      if (scopeChanged) onPeerSession?.();
    }

    if (channel) channel.onmessage = (event) => receive(event.data);
    else browser?.addEventListener("storage", (event) => {
      if (event.key === AUTH_SIGNAL_KEY && event.newValue?.startsWith("logout:")) receive({ type: "logout", reason: "logout" });
    });

    function currentSession() {
      return { accessToken, refreshToken: getRefreshToken(), user,
        accessTokenExpiresIn: Math.max(0, (accessTokenExpiresAt - now()) / 1000) };
    }

    function waitForRotation(token, requestEpoch) {
      if (epoch !== requestEpoch || getRefreshToken() !== token) return Promise.resolve();
      return new Promise((resolve) => {
        const timer = scheduleTimeout(() => waitForPeer?.(), REFRESH_RACE_WAIT_MS);
        waitForPeer = () => {
          clearScheduledTimeout(timer);
          waitForPeer = null;
          resolve();
        };
      });
    }

    function setRefreshToken(token) {
      if (token) storage.setItem(REFRESH_TOKEN_KEY, token);
      else storage.removeItem(REFRESH_TOKEN_KEY);
    }

    function getRefreshToken() {
      return storage.getItem(REFRESH_TOKEN_KEY) || null;
    }

    function clearTimer() {
      if (refreshTimerHandle !== null) {
        clearScheduledTimeout(refreshTimerHandle);
        refreshTimerHandle = null;
      }
    }

    function clearSession() {
      accessToken = null;
      accessTokenExpiresAt = 0;
      user = null;
      setRefreshToken(null);
      clearTimer();
    }

    function applySession(sessionResult, expiresAt, fromPeer = false) {
      accessToken = sessionResult.accessToken;
      const ttlSeconds = Number(sessionResult.accessTokenExpiresIn) || 0;
      accessTokenExpiresAt = expiresAt ?? (now() + ttlSeconds * 1000);
      user = sessionResult.user || null;
      setRefreshToken(sessionResult.refreshToken || null);
      scheduleRefresh(undefined, fromPeer);
    }

    function scheduleRefresh(retryDelay, fromPeer = false) {
      clearTimer();
      if (!accessToken) return;
      const remaining = accessTokenExpiresAt - now();
      const peerDelay = fromPeer ? Math.min(REFRESH_RACE_WAIT_MS, refreshLeadMs) : 0;
      const delay = retryDelay ?? Math.max(0, remaining - refreshLeadMs + peerDelay);
      // Devolve a própria promise (em vez de só disparar e ignorar) para que
      // um scheduler de teste com relógio controlado consiga aguardar o
      // ciclo inteiro de uma renovação preventiva de forma determinística.
      refreshTimerHandle = scheduleTimeout(() => preventiveRefresh(), delay);
    }

    async function preventiveRefresh() {
      if (!getRefreshToken()) return;
      const startEpoch = epoch;
      try {
        await doRefresh();
      } catch (err) {
        if (err && (err.code === "REFRESH_INVALID" || err.code === "REFRESH_REUSE_DETECTED")) {
          // P2: só a geração que pediu o refresh pode ser encerrada por ele. Se
          // um logout/login virou o epoch (usuário B), a falha de A não derruba
          // B. expire() é o mesmo encerramento do Sair e notifica uma vez.
          if (epoch === startEpoch) expire(err.code);
          return;
        }
        if (err && err.code === "SESSION_CLOSED") return; // logout já encerrou a sessão local; nada a reagendar.
        // Falha de A com B na sessão: o timer de B já foi agendado no login.
        if (epoch !== startEpoch) return;
        // Falha de rede (OFFLINE) ou indisponibilidade: não desloga agora.
        // Tenta de novo na próxima janela, mantendo a sessão atual válida
        // até o accessToken expirar de fato.
        scheduleRefresh(err?.status === 429
          ? Math.min(2147483647, Math.max(1, err.retryAfter ?? 60) * 1000) : undefined);
      }
    }

    async function doRefresh(companyId) {
      const target = companyId ? String(companyId).trim() : null;
      const startEpoch = epoch;
      while (refreshInFlight && epoch === startEpoch) {
        // Só o MESMO alvo pode reaproveitar a renovação em voo. A troca de
        // empresa nunca herda o refresh preventivo da empresa atual: ele
        // responde sem companyId e a UI ativaria a empresa antiga (P1.2).
        if (refreshInFlight.target === target) return refreshInFlight.promise;
        // Também não se dispara um segundo refresh em paralelo com o mesmo
        // refresh token: o servidor rotaciona no primeiro e o segundo seria
        // REFRESH_REUSE_DETECTED. Espera o que está em voo terminar (o token
        // vigente passa a ser o novo) e só então renova para o alvo pedido.
        try {
          await refreshInFlight.promise;
        } catch {
          // O erro pertence a quem pediu a renovação em voo; a troca segue e
          // falha em doRefresh se o token tiver sido invalidado.
        }
      }
      if (epoch !== startEpoch) {
        // 9qdVmH9Q: a espera atravessou logout/login. A troca enfileirada
        // pertence a sessao A; com a sessao B no lugar nao pode usar o token
        // de B nem trocar a empresa de B.
        const closed = new Error("Sessao encerrada antes da troca enfileirada.");
        closed.code = "SESSION_CLOSED";
        throw closed;
      }
      const token = getRefreshToken();
      if (!token) {
        const err = new Error("Sem sessão para renovar.");
        // P3 (parecer 98185c0): se o epoch mudou durante a espera, o logout já
        // encerrou a sessão; SESSION_CLOSED evita pintar REFRESH_INVALID cru no
        // seletor numa troca enfileirada. Sem mudança de epoch, segue o código
        // antigo.
        err.code = epoch !== startEpoch ? "SESSION_CLOSED" : "REFRESH_INVALID";
        throw err;
      }
      const requestEpoch = epoch;
      const entry = { target, promise: null };
      entry.promise = renew(token, target, requestEpoch)
        .then(
          (result) => {
            if (refreshInFlight === entry) refreshInFlight = null;
            return result;
          },
          (err) => {
            if (refreshInFlight === entry) refreshInFlight = null;
            throw err;
          },
        );
      refreshInFlight = entry;
      return entry.promise;
    }

    async function renew(token, target, requestEpoch, canRetry = true) {
      if (lastRefreshIdempotencyKey.forToken !== token) {
        lastRefreshIdempotencyKey = { forToken: token, key: randomToken() };
      }
      let result;
      try {
        result = await api.refresh(token, target, lastRefreshIdempotencyKey.key);
      } catch (err) {
        if (err?.status !== 409 || err.code !== "REFRESH_RACE") throw err;
        await waitForRotation(token, requestEpoch);
        if (epoch !== requestEpoch) throw sessionClosed();
        const adopted = getRefreshToken();
        if (!adopted || adopted === token) {
          endLocalSession();
          onSessionExpired("REFRESH_RACE_TIMEOUT");
          throw Object.assign(new Error("Sessão expirada. Entre novamente."), { code: "REFRESH_RACE_TIMEOUT" });
        }
        if (!target || user?.companyId === target) return currentSession();
        if (canRetry) return renew(adopted, target, requestEpoch, false);
        throw Object.assign(new Error("A empresa foi alterada em outra aba."), { code: "TENANT_MISMATCH" });
      }
      if (epoch !== requestEpoch) throw sessionClosed();
      // A resposta pode ser um replay idempotente já superado por outra aba.
      if (getRefreshToken() !== token) return currentSession();
      applySession(result);
      publish("refresh", token);
      return result;
    }

    function sessionClosed() {
      return Object.assign(new Error("Sessão encerrada antes da renovação concluir."), { code: "SESSION_CLOSED" });
    }

    // Troca de empresa na tela principal (correção de fluxo, decisão de
    // Ronaldo em 29/11/2026, §1.3/§3): reusa /v1/auth/refresh com companyId
    // novo (ADR 0048 §8). Em ErrCompanyNotAllowed o backend nunca roda o
    // refresh token (login_service.go: a checagem de acesso à empresa ocorre
    // antes de RotateRefreshToken) — então aqui também, como applySession só
    // é chamado no `then` de sucesso, a sessão atual permanece intacta e o
    // erro só precisa ser mostrado pelo chamador, sem deslogar.
    //
    // Já REFRESH_INVALID/REFRESH_REUSE_DETECTED (hPHaplP7) significam refresh
    // token revogado/rotacionado: não há como renovar nem trocar, e a sessão
    // local encerra pelo mesmo expire() da renovação preventiva. O epoch do
    // envio é conferido para que a recusa tardia de A não derrube a sessão de
    // B (logout/login na mesma aba).
    function switchCompany(companyId) {
      const target = String(companyId || "").trim();
      if (!target) {
        const err = new Error("Empresa é obrigatória para troca.");
        err.code = "VALIDATION_ERROR";
        return Promise.reject(err);
      }
      const startEpoch = epoch;
      return doRefresh(target).catch((err) => {
        if (!err || (err.code !== "REFRESH_INVALID" && err.code !== "REFRESH_REUSE_DETECTED")) throw err;
        // REFRESH_INVALID/REUSE na troca encerra a sessao como a renovacao
        // preventiva. Guarda de epoch: a recusa de A nao pode derrubar B, e
        // nesse caso fica silenciosa (SESSION_CLOSED).
        if (epoch !== startEpoch) {
          const stale = new Error("Sessao encerrada antes da troca de empresa.");
          stale.code = "SESSION_CLOSED";
          throw stale;
        }
        expire(err.code);
        const closed = new Error("Sessao encerrada na troca de empresa.");
        closed.code = "SESSION_CLOSED";
        throw closed;
      });
    }

    async function login(email, password, companyId) {
      const generation = epoch;
      const payload = await api.login(email, password, companyId);
      if (epoch !== generation) throw sessionClosed();
      return finishAuthentication(payload);
    }

    async function completeActivation(token, password, companyId) {
      const generation = epoch;
      const payload = await api.completeActivation(token, password, companyId);
      if (epoch !== generation) throw sessionClosed();
      return finishAuthentication(payload);
    }

    function finishAuthentication(payload) {
      if (payload && payload.status === "company_selection_required") {
        return { status: "company_selection_required", companies: payload.companies || [] };
      }
      endLocalSession();
      applySession(payload);
      publish("login");
      return { status: "authenticated", user: payload.user || null };
    }

    async function logout(broadcast = true) {
      const tokenAtLogout = accessToken;
      const refreshTokenAtLogout = getRefreshToken();
      endLocalSession();
      if (broadcast) publish("logout");
      if (tokenAtLogout && refreshTokenAtLogout) {
        try {
          await api.logout(tokenAtLogout, refreshTokenAtLogout);
        } catch (_) {
          // Falha de rede/servidor no logout é tolerada: a sessão local já
          // está encerrada, que é a garantia exigida pelo critério de aceite.
        }
      }
    }

    // Encerramento local por expiração/401: usa o MESMO logout() (epoch++ e
    // clearSession antes da rede) e notifica uma única vez. Chamadas repetidas
    // de 401 depois da primeira não fazem nada.
    function expire(reason) {
      if (!accessToken && !getRefreshToken()) return false;
      void logout(false);
      onSessionExpired(reason || "UNAUTHORIZED");
      return true;
    }

    function getAccessToken() {
      return accessToken;
    }

    function hasRefreshToken() {
      return !!getRefreshToken();
    }

    function isAuthenticated() {
      return !!accessToken && now() < accessTokenExpiresAt;
    }

    function currentUser() {
      return user;
    }

    // refreshNow expõe doRefresh para o guarda de rota (route-guard.js)
    // tentar uma renovação silenciosa antes de decidir redirecionar.
    function refreshNow() {
      return doRefresh();
    }

    return {
      login,
      completeActivation,
      logout,
      expire,
      setOnSessionExpired,
      setOnPeerSession(handler) {
        onPeerSession = handler;
        return () => { onPeerSession = null; };
      },
      restoreFromPeer,
      peerLogoutNotice: (locale) => peerLogout ? ({
        "es-419": "Sesión cerrada en otra pestaña",
      }[locale] || "Sessão encerrada em outra aba") : "",
      refreshNow,
      switchCompany,
      getAccessToken,
      hasRefreshToken,
      isAuthenticated,
      currentUser,
      // Expostos só para teste com relógio controlado (critério de aceite 6):
      _scheduleRefresh: scheduleRefresh,
      _preventiveRefresh: preventiveRefresh,
    };
  }

  // Restauração da sessão no boot do SPA (cartão Qr8O3EIX).
  //
  // O accessToken vive só em memória (auth-session.js), então todo F5 o perde.
  // O refreshToken sobrevive no sessionStorage; o desenho (auth-01d-telas-login
  // §3.2/§3.3) exige renovação silenciosa ao abrir, antes de decidir entre o
  // login e o app. Este módulo é o ponto único dessa decisão, fora do entry para
  // poder ser testado sem montar a tela.
  //
  // Saídas:
  //   "authenticated"  sessão válida (já estava ou a renovação confirmou);
  //   "anonymous"      sem refreshToken, ou a geração mudou durante a renovação;
  //   "expired"        REFRESH_INVALID/REUSE: refreshToken revogado; a sessão
  //                    já foi encerrada e o chamador mostra a faixa de expiração;
  //   "offline"        falha não autenticacional (rede/5xx): NÃO limpa o token.

  async function restoreSession(session) {
    if (!session || typeof session.isAuthenticated !== "function") return "anonymous";
    if (session.isAuthenticated()) return "authenticated";
    if (!session.hasRefreshToken()) return session.restoreFromPeer();
    // Geração que pediu a restauração: no reload o accessToken é null. Se um
    // login/logout acontecer enquanto o refresh está em voo, a sessão já é
    // outra e a recusa desta geração não pode encerrá-la (mesma guarda de epoch
    // usada na troca de empresa e na renovação preventiva).
    const generationToken = session.getAccessToken();
    try {
      await session.refreshNow();
    } catch (err) {
      const code = err && err.code;
      if (session.getAccessToken() !== generationToken) return "anonymous";
      if (code === "REFRESH_INVALID" || code === "REFRESH_REUSE_DETECTED") {
        session.expire?.(code);
        return "expired";
      }
      if (code === "REFRESH_RACE_TIMEOUT") return "expired";
      if (code === "SESSION_CLOSED") return "anonymous";
      return "offline";
    }
    return session.isAuthenticated() ? "authenticated" : "anonymous";
  }

  return { createAuthSession, restoreSession, REFRESH_TOKEN_KEY };
});
