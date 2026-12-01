/* Cliente API da loja (Amparius).
 *
 * Consome a API Go da célula em dois modos, escolhidos pela presença dos
 * campos de `window.AMPARIUS_CONFIG`:
 *
 *   - `accessToken`  -> rotas autenticadas `/v1/...` (Authorization: Bearer);
 *   - `devTenantId`  -> rotas de desenvolvimento `/_dev/...` com o escopo de
 *                       tenant/empresa vindo dos cabeçalhos
 *                       X-Amparius-Development-Tenant-ID / -Company-ID
 *                       (APP_ENV=development + ENABLE_DEV_ONBOARDING).
 *
 * Sem nenhum dos dois, o cliente permanece no modo demonstração sintético e
 * este módulo não faz chamadas. As formas de sucesso e erro de produção e de
 * desenvolvimento são normalizadas para um formato único consumido pela UI.
 */
(function (root, factory) {
  const api = factory();
  if (typeof module === "object" && module.exports) {
    module.exports = api;
  }
  if (root) {
    root.AmpariusClientAPIFactory = api.createClientAPI;
    root.AmpariusClientAPI = api.createClientAPI(root.AMPARIUS_CONFIG || {});
  }
})(typeof self !== "undefined" ? self : (typeof globalThis !== "undefined" ? globalThis : this), function () {
  "use strict";

  const DEV_TENANT_HEADER = "X-Amparius-Development-Tenant-ID";
  const DEV_COMPANY_HEADER = "X-Amparius-Development-Company-ID";

  function isOfflineError(err) {
    return !!(err && err.code === "OFFLINE");
  }

  function statusToCode(status) {
    if (status === 0) return "OFFLINE";
    if (status === 401) return "AUTHENTICATION_REQUIRED";
    if (status === 403) return "PERMISSION_DENIED";
    if (status === 404) return "NOT_FOUND";
    if (status === 409) return "CONFLICT";
    if (status >= 500) return "UNAVAILABLE";
    return "HTTP_ERROR";
  }

  function normalizeError(payload, status) {
    const err = new Error("Falha na requisição");
    err.status = status;
    err.traceId = null;
    // Envelope de produção: { code, message, details, traceId }.
    if (payload && typeof payload === "object" && typeof payload.code === "string") {
      err.code = payload.code;
      err.message = payload.message || payload.code;
      err.traceId = payload.traceId || null;
      err.details = payload.details || {};
      return err;
    }
    // Envelope dev do middleware de escopo: { error: { code, message } }.
    if (payload && payload.error && typeof payload.error === "object" && typeof payload.error.code === "string") {
      err.code = payload.error.code;
      err.message = payload.error.message || payload.error.code;
      return err;
    }
    // Envelope dev dos handlers: { status: "error", error: "mensagem" }.
    if (payload && typeof payload.error === "string") {
      err.code = statusToCode(status);
      err.message = payload.error;
      return err;
    }
    err.code = statusToCode(status);
    return err;
  }

  function createClientAPI(config) {
    config = config || {};
    const apiBase = String(config.apiBase || "/").replace(/\/+$/, "");
    const accessToken = String(config.accessToken || "").trim();
    const devTenantId = String(config.devTenantId || "").trim();
    const devCompanyId = String(config.devCompanyId || "").trim();
    const fetchImpl = config.fetch || (typeof fetch !== "undefined" ? fetch : null);

    const mode = accessToken ? "bearer" : (devTenantId ? "dev" : null);
    const configured = mode !== null;

    function buildHeaders(extra) {
      const headers = Object.assign({ Accept: "application/json" }, extra || {});
      if (accessToken) headers.Authorization = "Bearer " + accessToken;
      if (mode === "dev") {
        headers[DEV_TENANT_HEADER] = devTenantId;
        if (devCompanyId) headers[DEV_COMPANY_HEADER] = devCompanyId;
      }
      return headers;
    }

    function buildQuery(params) {
      const filtered = Object.entries(params || {}).filter(([, v]) => v !== null && v !== undefined && v !== "");
      if (filtered.length === 0) return "";
      return "?" + new URLSearchParams(filtered).toString();
    }

    async function request(path, options) {
      options = options || {};
      if (!fetchImpl) {
        const err = new Error("Sem transporte de rede disponível.");
        err.code = "OFFLINE";
        err.status = 0;
        throw err;
      }
      const method = options.method || "GET";
      const headers = buildHeaders();
      const init = { method, headers };
      if (options.privateRead) {
        init.cache = "no-store";
        init.redirect = "error";
      }
      if (options.body !== undefined && options.body !== null) {
        headers["Content-Type"] = "application/json";
        init.body = JSON.stringify(options.body);
      }
      let response;
      try {
        response = await fetchImpl(apiBase + path + buildQuery(options.query), init);
      } catch (cause) {
        const err = new Error("Sem conexão com o servidor.");
        err.code = "OFFLINE";
        err.status = 0;
        err.cause = cause;
        throw err;
      }
      let payload = {};
      try {
        payload = options.readJSON && response.ok ? await options.readJSON(response) : await response.json();
      } catch (_) {
        payload = {};
      }
      if (!response.ok) {
        throw normalizeError(payload, response.status);
      }
      return payload;
    }

    function pickItems(payload, keys) {
      for (const key of keys) {
        if (payload && Array.isArray(payload[key])) return payload[key];
      }
      return [];
    }

    function pickObject(payload, keys) {
      for (const key of keys) {
        if (payload && payload[key] && typeof payload[key] === "object") return payload[key];
      }
      return payload || {};
    }

    function partyFrom(raw) {
      const name = raw.display_name || raw.displayName || raw.civil_name || raw.civilName || raw.name || "";
      return { id: raw.id, name: name, document: raw.document || "" };
    }

    async function searchParties(q, opts) {
      opts = opts || {};
      const term = String(q || "").trim();
      if (!term) return [];
      const dev = mode === "dev";
      const path = dev ? "/_dev/parties" : "/v1/parties";
      const payload = await request(path, {
        query: { q: term, limit: opts.limit || (dev ? undefined : 25) },
      });
      const items = dev ? payload.parties || [] : payload.items || [];
      return items.map(partyFrom);
    }

    async function createParty(fields) {
      fields = fields || {};
      const dev = mode === "dev";
      const body = { name: fields.name };
      if (fields.document) body.document = fields.document;
      if (fields.socialName) body.social_name = fields.socialName;
      if (dev) body.kind = "person";
      const payload = await request(dev ? "/_dev/parties" : "/v1/parties", { method: "POST", body });
      return partyFrom(pickObject(payload, ["party"]));
    }

    async function createDeceased(fields) {
      fields = fields || {};
      const dev = mode === "dev";
      let path = dev ? "/_dev/deceased" : "/v1/deceased";
      let body;
      if (dev) {
        body = { person_id: fields.personId, death_at: fields.deathAt };
        if (fields.deathCertificate) body.death_certificate = fields.deathCertificate;
        if (fields.burialSite) body.burial_site = fields.burialSite;
      } else {
        body = { personId: fields.personId, deathAt: fields.deathAt };
        if (fields.deathCertificate) body.deathCertificate = fields.deathCertificate;
        if (fields.burialSite) body.burialSite = fields.burialSite;
      }
      const payload = await request(path, { method: "POST", body });
      const created = pickObject(payload, ["deceased"]);
      return { id: created.id, personId: created.person_id || created.personId || fields.personId };
    }

    async function createFamilyLink(fields) {
      fields = fields || {};
      const dev = mode === "dev";
      let path;
      let body;
      if (dev) {
        path = "/_dev/family-links";
        body = { deceased_id: fields.deceasedId, person_id: fields.personId, relation: fields.relation };
      } else {
        path = "/v1/deceased/" + encodeURIComponent(fields.deceasedId) + "/family-links";
        body = { personId: fields.personId, relation: fields.relation, consentEvidenceRef: fields.consentEvidenceRef };
      }
      const payload = await request(path, { method: "POST", body });
      const created = pickObject(payload, ["family_link"]);
      return { id: created.id, relation: created.relation || fields.relation };
    }

    function legalEntityFrom(raw) {
      raw = raw || {};
      return {
        id: raw.id,
        legalName: raw.legalName || "",
        cnpj: raw.cnpj || "",
        tradeName: raw.tradeName || "",
        stateRegistration: raw.stateRegistration || "",
        municipalRegistration: raw.municipalRegistration || "",
        status: raw.status || "",
      };
    }

    function contactFrom(raw) {
      return { id: raw.id, partyId: raw.partyId, kind: raw.kind, value: raw.value, primary: !!raw.primary };
    }

    function addressFrom(raw) {
      return {
        id: raw.id, partyId: raw.partyId, street: raw.street, number: raw.number,
        city: raw.city, state: raw.state, zip: raw.zip, primary: !!raw.primary,
      };
    }

    function representativeFrom(raw) {
      return {
        id: raw.id, companyId: raw.companyId, personId: raw.personId, role: raw.role,
        name: raw.displayName || raw.civilName || "",
      };
    }

    function requireId(value, label) {
      const id = String(value || "").trim();
      if (!id) {
        const err = new Error(label + " é obrigatório.");
        err.code = "VALIDATION_ERROR";
        err.status = 400;
        throw err;
      }
      return encodeURIComponent(id);
    }

    // Pessoa jurídica (issue #78). O corpo nunca leva tenant, empresa, kind
    // nem status: o escopo vem do principal autenticado ou do cabeçalho dev.
    async function createLegalEntity(fields) {
      fields = fields || {};
      const body = { legalName: fields.legalName, cnpj: fields.cnpj };
      if (fields.tradeName) body.tradeName = fields.tradeName;
      if (fields.stateRegistration) body.stateRegistration = fields.stateRegistration;
      if (fields.municipalRegistration) body.municipalRegistration = fields.municipalRegistration;
      const path = mode === "dev" ? "/_dev/legal-entities" : "/v1/legal-entities";
      return legalEntityFrom(await request(path, { method: "POST", body }));
    }

    async function searchLegalEntities(q, opts) {
      opts = opts || {};
      const term = String(q || "").trim();
      if (!term || !mode) return [];
      const path = mode === "dev" ? "/_dev/legal-entities" : "/v1/legal-entities";
      const payload = await request(path, { query: { q: term, limit: opts.limit || 25 } });
      return pickItems(payload, ["items"]).map(legalEntityFrom);
    }

    async function getLegalEntity(id) {
      const safeId = requireId(id, "Pessoa jurídica");
      const path = (mode === "dev" ? "/_dev/legal-entities/" : "/v1/legal-entities/") + safeId;
      const payload = await request(path);
      const entity = legalEntityFrom(payload);
      entity.contacts = pickItems(payload, ["contacts"]).map(contactFrom);
      entity.addresses = pickItems(payload, ["addresses"]).map(addressFrom);
      entity.representatives = pickItems(payload, ["representatives"]).map(representativeFrom);
      return entity;
    }

    async function addContact(partyId, fields) {
      fields = fields || {};
      const safeId = requireId(partyId, "Cadastro");
      const body = { kind: fields.kind, value: fields.value };
      if (fields.primary) body.primary = true;
      const path = (mode === "dev" ? "/_dev/parties/" : "/v1/parties/") + safeId + "/contacts";
      return contactFrom(await request(path, { method: "POST", body }));
    }

    async function addAddress(partyId, fields) {
      fields = fields || {};
      const safeId = requireId(partyId, "Cadastro");
      const body = {
        street: fields.street, number: fields.number, city: fields.city,
        state: fields.state, zip: fields.zip,
      };
      if (fields.primary) body.primary = true;
      const path = (mode === "dev" ? "/_dev/parties/" : "/v1/parties/") + safeId + "/addresses";
      return addressFrom(await request(path, { method: "POST", body }));
    }

    async function addRepresentative(legalEntityId, fields) {
      fields = fields || {};
      const safeId = requireId(legalEntityId, "Pessoa jurídica");
      const body = { personId: fields.personId, role: fields.role };
      const path = (mode === "dev" ? "/_dev/legal-entities/" : "/v1/legal-entities/") + safeId + "/representatives";
      return representativeFrom(await request(path, { method: "POST", body }));
    }

    async function searchServices(q, opts) {
      opts = opts || {};
      const term = String(q || "").trim();
      const dev = mode === "dev";
      const path = dev ? "/_dev/catalog/items" : "/v1/catalog/items";
      const payload = await request(path, {
        query: { q: term, limit: opts.limit || (dev ? undefined : 50) },
      });
      return pickItems(payload, ["items"]).map((raw) => ({
        id: raw.id,
        name: raw.name,
        unit: raw.unit,
      }));
    }

    async function searchPriceLists(on, opts) {
      opts = opts || {};
      const dev = mode === "dev";
      const path = dev ? "/_dev/catalog/price-lists" : "/v1/catalog/price-lists";
      const payload = await request(path, {
        query: { on: on || undefined, q: opts.q || undefined, limit: opts.limit || (dev ? undefined : 50) },
      });
      return pickItems(payload, ["price_lists", "items"]).map((raw) => ({
        id: raw.id,
        name: raw.name,
        validFrom: raw.valid_from || raw.validFrom || "",
      }));
    }

    function privateRead(path, query, readJSON) {
      if (mode !== "bearer") throw normalizeError(null, 401);
      return request(path, { query, readJSON, privateRead: true });
    }

    function invalidReadResponse() {
      return new Error("Resposta de leitura inválida.");
    }

    async function listAgenda({ date, timeZone }) {
      const payload = await privateRead("/v1/funeral/agenda", { date, time_zone: timeZone });
      if (!payload?.window || payload.window.date !== date || payload.window.time_zone !== timeZone ||
          !Array.isArray(payload.items) || !Array.isArray(payload.pending)) {
        throw invalidReadResponse();
      }
      return payload;
    }

    async function readTitleJSON(response) {
      // A API envia int64 como números JSON. Preserve os dígitos antes de
      // formatar centavos e rejeite números inexatos em navegadores antigos.
      return JSON.parse(await response.text(), (key, value, context) => {
        if (key !== "amount_cents" || typeof value !== "number") return value;
        if (/^\d+$/.test(context?.source || "")) return BigInt(context.source);
        return Number.isSafeInteger(value) ? BigInt(value) : value;
      });
    }

    // GET /v1/companies (identity.user_company, não todas as empresas do
    // tenant — ver controlplane/http.go Companies + Repository.ListUserCompanies).
    // Fonte autenticada para o controle "Trocar de empresa" da tela principal
    // (correção de fluxo, decisão de Ronaldo em 29/11/2026, §1.3/§3). cnpj já
    // vem mascarado do backend (companyResponse -> identity.MaskDocument),
    // igual ao que acontece em company_selection_required do login.
    function companyFrom(raw) {
      raw = raw || {};
      return { id: raw.id, legalName: raw.legalName || "", cnpj: raw.cnpj || "" };
    }

    async function listCompanies(opts) {
      opts = opts || {};
      const payload = await privateRead("/v1/companies", { cursor: opts.cursor, limit: opts.limit || 50 });
      return { items: pickItems(payload, ["items"]).map(companyFrom), nextCursor: payload.nextCursor || null };
    }

    async function listTitles({ status, direction, dueFrom, dueTo, cursor, limit } = {}) {
      const payload = await privateRead("/v1/finance/titles", {
        status, direction, due_from: dueFrom, due_to: dueTo, cursor, limit: limit || 50,
      }, readTitleJSON);
      if (!Array.isArray(payload?.items) ||
          payload.items.some((item) => typeof item?.amount_cents !== "bigint" || item.amount_cents < 0n) ||
          (payload.next_cursor !== undefined && typeof payload.next_cursor !== "string")) {
        throw invalidReadResponse();
      }
      return { items: payload.items, nextCursor: payload.next_cursor || null };
    }

    // --- AUTH-01D.1: login/refresh/logout do emissor próprio de tenant ---
    //
    // Estas três funções não dependem de `mode`/`configured`: o login ocorre
    // antes de existir qualquer accessToken configurado. Por isso montam o
    // próprio cabeçalho em vez de usar `buildHeaders()`/`request()`, que
    // capturam o `accessToken` fixo da config no momento da construção do
    // cliente (ver `createClientAPI`). `logout` recebe o access token vigente
    // como parâmetro porque ele vive apenas em memória no módulo de sessão
    // (nunca em `config`), nunca no fechamento deste módulo.
    async function authRequest(path, { method, headers, body } = {}) {
      if (!fetchImpl) {
        const err = new Error("Sem transporte de rede disponível.");
        err.code = "OFFLINE";
        err.status = 0;
        throw err;
      }
      const init = {
        method: method || "POST",
        headers: Object.assign({ Accept: "application/json" }, headers || {}),
        cache: "no-store",
      };
      if (body !== undefined) {
        init.headers["Content-Type"] = "application/json";
        init.body = JSON.stringify(body);
      }
      let response;
      try {
        response = await fetchImpl(apiBase + path, init);
      } catch (cause) {
        const err = new Error("Sem conexão com o servidor.");
        err.code = "OFFLINE";
        err.status = 0;
        err.cause = cause;
        throw err;
      }
      let payload = {};
      try {
        payload = await response.json();
      } catch (_) {
        payload = {};
      }
      if (!response.ok) {
        throw normalizeError(payload, response.status);
      }
      return payload;
    }

    // login devolve ou a sessão completa (accessToken/refreshToken/user) ou
    // `{status:"company_selection_required", companies:[...]}` (contrato
    // auth-login-v1) — nunca um erro para o caso de ambiguidade de empresa.
    async function login(email, password, companyId) {
      const body = { email: String(email || ""), password: String(password || "") };
      if (companyId) body.companyId = String(companyId);
      return authRequest("/v1/auth/login", { body });
    }

    // refresh sempre roda os dois tokens (contrato). idempotencyKey evita que
    // uma nova tentativa com o mesmo refreshToken dispare
    // REFRESH_REUSE_DETECTED por engano (retry de rede).
    async function refresh(refreshToken, companyId, idempotencyKey) {
      const body = { refreshToken: String(refreshToken || "") };
      if (companyId) body.companyId = String(companyId);
      const headers = {};
      if (idempotencyKey) headers["Idempotency-Key"] = String(idempotencyKey);
      return authRequest("/v1/auth/refresh", { body, headers });
    }

    // logout é tolerante a falha no chamador (módulo de sessão): aqui só se
    // propaga o erro real da rede/servidor, quem decide ignorar é quem chama.
    async function logout(accessToken, refreshToken) {
      const headers = {};
      if (accessToken) headers.Authorization = "Bearer " + String(accessToken);
      return authRequest("/v1/auth/logout", { body: { refreshToken: String(refreshToken || "") }, headers });
    }

    return {
      configured,
      mode,
      apiBase,
      isOfflineError,
      normalizeError,
      login,
      refresh,
      logout,
      searchParties,
      createParty,
      createDeceased,
      createFamilyLink,
      createLegalEntity,
      searchLegalEntities,
      getLegalEntity,
      addContact,
      addAddress,
      addRepresentative,
      searchServices,
      searchPriceLists,
      listAgenda,
      listTitles,
      listCompanies,
    };
  }

  return { createClientAPI };
});
