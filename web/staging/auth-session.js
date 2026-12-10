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

    function applySession(sessionResult) {
      accessToken = sessionResult.accessToken;
      const ttlSeconds = Number(sessionResult.accessTokenExpiresIn) || 0;
      accessTokenExpiresAt = now() + ttlSeconds * 1000;
      user = sessionResult.user || null;
      setRefreshToken(sessionResult.refreshToken || null);
      scheduleRefresh();
    }

    function scheduleRefresh(retryDelay) {
      clearTimer();
      if (!accessToken) return;
      const delay = retryDelay ?? Math.max(0, (accessTokenExpiresAt - now()) - refreshLeadMs);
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
      if (refreshInFlight) {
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
      if (lastRefreshIdempotencyKey.forToken !== token) {
        lastRefreshIdempotencyKey = { forToken: token, key: randomToken() };
      }
      const idempotencyKey = lastRefreshIdempotencyKey.key;
      const requestEpoch = epoch;
      const entry = { target, promise: null };
      entry.promise = api.refresh(token, target, idempotencyKey)
        .then((result) => {
          if (epoch !== requestEpoch) {
            // logout() avançou a geração enquanto este refresh estava em
            // voo: a sessão local já foi encerrada, então o resultado
            // (tokens/usuário novos) nunca é aplicado (SHjZNXBg).
            const stale = new Error("Sessão encerrada antes da renovação concluir.");
            stale.code = "SESSION_CLOSED";
            throw stale;
          }
          applySession(result);
          return result;
        })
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
      return finishAuthentication(await api.login(email, password, companyId));
    }

    async function completeActivation(token, password, companyId) {
      return finishAuthentication(await api.completeActivation(token, password, companyId));
    }

    function finishAuthentication(payload) {
      if (payload && payload.status === "company_selection_required") {
        return { status: "company_selection_required", companies: payload.companies || [] };
      }
      applySession(payload);
      return { status: "authenticated", user: payload.user || null };
    }

    async function logout() {
      epoch += 1; // SHjZNXBg: invalida qualquer renovação (preventiva ou switchCompany) já em voo.
      // refreshInFlight pertence à geração que está sendo encerrada: sem
      // zerar aqui, um login() OU refreshNow() seguinte (mesmo alvo, ex. a
      // renovação preventiva de um novo usuário B) reaproveitaria a promise
      // antiga em doRefresh() e herdaria o SESSION_CLOSED de A, em vez de
      // disparar uma chamada nova (parecer do Analista em 9e1bc2d).
      refreshInFlight = null;
      const tokenAtLogout = accessToken;
      const refreshTokenAtLogout = getRefreshToken();
      // Limpa o armazenamento ANTES de chamar a rede: logout precisa encerrar
      // a sessão local mesmo que /v1/auth/logout responda 500 ou dê timeout.
      clearSession();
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
      void logout();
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

  return { createAuthSession, REFRESH_TOKEN_KEY };
});
