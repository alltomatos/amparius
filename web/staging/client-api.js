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
    if (status === 429) return "RATE_LIMITED";
    if (status >= 500) return "UNAVAILABLE";
    return "HTTP_ERROR";
  }

  function normalizeError(payload, status, headers) {
    const err = new Error("Falha na requisição");
    err.status = status;
    err.traceId = null;
    if (status === 429) {
      const value = headers?.get?.("Retry-After")?.trim();
      const seconds = /^\d+$/.test(value || "") ? Number(value)
        : value ? Math.max(0, Math.ceil((Date.parse(value) - Date.now()) / 1000)) : NaN;
      err.retryAfter = Number.isSafeInteger(seconds) ? seconds : null;
    }
    // Envelope de produção: { code, message, details, traceId }.
    if (payload && typeof payload === "object" && typeof payload.code === "string") {
      err.code = payload.code;
      err.message = payload.message || payload.code;
      err.traceId = payload.traceId || null;
      err.details = payload.details || {};
      // Pedido de aprovação aparece em mais de um fluxo: APPROVAL_REQUIRED
      // (baixa acima do teto) e CASH_TOLERANCE_EXCEEDED (fechamento de caixa
      // com diferença). Preservar o id sempre que o corpo trouxer evita o
      // frontend adivinhar pelo status 409 qual dos dois aconteceu.
      if (typeof payload.approval_id === "string" && payload.approval_id) {
        err.approvalId = payload.approval_id;
      }
      // Tolerância aplicada vem na raiz do 409 CASH_TOLERANCE_EXCEEDED (nunca
      // em details, que no lote carrega a representação do lote).
      if ("tolerance_applied_level" in payload) {
        err.toleranceAppliedLevel = typeof payload.tolerance_applied_level === "string"
          ? payload.tolerance_applied_level : null;
        err.toleranceAppliedCents = Number.isSafeInteger(payload.tolerance_applied_cents)
          ? BigInt(payload.tolerance_applied_cents) : null;
      }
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
    // Provedor opcional: lê o token vigente a cada requisição. O app
    // autenticado (web/staging/app) guarda o access token só em memória na
    // sessão, então um token capturado na construção ficaria vazio depois do
    // login e toda leitura autenticada levaria 401. Sem provedor, o
    // comportamento anterior (token fixo de config) não muda.
    const tokenProvider = typeof config.accessTokenProvider === "function" ? config.accessTokenProvider : null;
    const devTenantId = String(config.devTenantId || "").trim();
    const devCompanyId = String(config.devCompanyId || "").trim();
    const fetchImpl = config.fetch || (typeof fetch !== "undefined" ? fetch : null);
    // Ponto unico do 401 (cartao 20FbV5N8): recebe o token REALMENTE enviado na
    // requisicao. O chamador (session.js) so encerra a sessao se ele ainda for
    // o vigente, mantendo a guarda do P1. Opcional: o client-api demo/dev roda
    // sem sessao.
    const onUnauthorized = typeof config.onUnauthorized === "function" ? config.onUnauthorized : null;

    const mode = accessToken || tokenProvider ? "bearer" : (devTenantId ? "dev" : null);
    const configured = mode !== null;

    function currentAccessToken() {
      return tokenProvider ? String(tokenProvider() || "").trim() : accessToken;
    }

    function buildHeaders(extra) {
      const headers = Object.assign({ Accept: "application/json" }, extra || {});
      const token = currentAccessToken();
      if (token) headers.Authorization = "Bearer " + token;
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
      const headers = buildHeaders(options.headers);
      const init = { method, headers };
      if (options.signal) init.signal = options.signal;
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
      if (response.ok && options.readResponse) return options.readResponse(response);
      let payload = {};
      try {
        payload = options.readJSON && response.ok ? await options.readJSON(response) : await response.json();
      } catch (_) {
        payload = {};
      }
      if (!response.ok) {
        if (response.status === 401 && onUnauthorized) {
          const used = String(headers.Authorization || "").replace(/^Bearer\s+/i, "");
          onUnauthorized(used);
        }
        throw normalizeError(payload, response.status, response.headers);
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

    function privateRead(path, query, readJSON, signal) {
      if (mode !== "bearer") throw normalizeError(null, 401);
      return request(path, { query, readJSON, signal, privateRead: true });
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

    async function getTitle(id) {
      const payload = await privateRead("/v1/finance/titles/" + requireId(id, "Título"), undefined, readCentsJSON);
      if (!payload?.id) throw invalidReadResponse();
      return payload;
    }

    async function listTitleItems(id, collection, query) {
      const path = "/v1/finance/titles/" + requireId(id, "Título") + "/" + collection;
      const payload = await privateRead(path, query, readCentsJSON);
      if (!Array.isArray(payload?.items)) throw invalidReadResponse();
      return payload.items;
    }

    async function listApprovals({ status, kind, subjectId } = {}) {
      const payload = await privateRead("/v1/finance/approvals", { status, kind, subject_id: subjectId }, readCentsJSON);
      if (!Array.isArray(payload?.items)) throw invalidReadResponse();
      return payload.items;
    }

    function decideApproval(id, { decision, note }) {
      return privateWrite("/v1/finance/approvals/" + requireId(id, "Pedido de aprovação") + "/decision", { decision, note });
    }

    async function getApproval(id, signal) {
      const payload = await privateRead(
        "/v1/finance/approvals/" + requireId(id, "Pedido de aprovação"), undefined, readCentsJSON, signal);
      if (!payload?.approval_id) throw invalidReadResponse();
      return payload;
    }

    async function previewSettlement(titleId, installmentId, query, signal) {
      const path = "/v1/finance/titles/" + requireId(titleId, "Título") +
        "/installments/" + requireId(installmentId, "Parcela") + "/settlement-preview";
      const preview = await privateRead(path, query, readCentsJSON, signal);
      if (preview?.installment_id !== installmentId ||
          typeof preview.total_due_cents !== "bigint" ||
          preview.payment_amount_cents !== (query.payment_amount_cents ?? preview.total_due_cents)) {
        throw invalidReadResponse();
      }
      return preview;
    }

    function settleInstallment(fields, key) {
      const { installment_id, amount_cents, method, reference, cash_session_id, paid_at, approval_id } = fields;
      const body = {
        installment_id, amount_cents: wireCents(amount_cents, "amount_cents", { positive: true }),
        method, reference, cash_session_id, paid_at, approval_id,
      };
      const bankAccountId = optionalUuid(fields.bank_account_id, "bank_account_id");
      if (bankAccountId) body.bank_account_id = bankAccountId;
      return privateWrite("/v1/finance/payments", body, idempotencyHeaders(key));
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

    async function costCenterPage(path, filters, signal) {
      const page = await privateRead(path, filters, undefined, signal);
      if (!Array.isArray(page?.items) ||
          (page.next_offset != null && (!Number.isSafeInteger(page.next_offset) ||
            page.next_offset <= (filters.offset ?? 0)))) throw invalidReadResponse();
      return page;
    }

    function listCostCenters(filters, signal) {
      const company_id = requireId(filters?.company_id, "Empresa");
      return costCenterPage("/v1/finance/cost-centers", { ...filters, company_id }, signal);
    }

    function getTitleCostCenterHistory(id, filters = {}, signal) {
      return costCenterPage("/v1/finance/titles/" + requireId(id, "Título") +
        "/cost-center-history", filters, signal);
    }

    function reclassifyTitleCostCenter(id, body, key) {
      return privateWrite("/v1/finance/titles/" + requireId(id, "Título") + "/cost-center",
        body, idempotencyHeaders(key), "PATCH", readCentsJSON);
    }

    function listCategories(filters, signal) {
      return privateRead("/v1/finance/categories", filters, undefined, signal);
    }

    function createCategory(body, key) {
      return privateWrite("/v1/finance/categories", body, idempotencyHeaders(key));
    }

    function updateCategory(id, body) {
      return privateWrite("/v1/finance/categories/" + requireId(id, "Categoria"), body, undefined, "PATCH");
    }

    const MAX_FINANCE_AMOUNT_CENTS = 999999999999999;
    const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

    function requireUuid(value, label) {
      const id = String(value || "").trim();
      if (!UUID_PATTERN.test(id)) throw invalidAmountError(label);
      return id;
    }

    function optionalUuid(value, label) {
      if (value === undefined || value === null || value === "") return undefined;
      return requireUuid(value, label);
    }

    function bankAccountFrom(raw) {
      if (!raw || typeof raw !== "object" || typeof raw.id !== "string" ||
          typeof raw.company_id !== "string" || typeof raw.name !== "string" ||
          !["checking", "savings", "cash"].includes(raw.kind) ||
          !["active", "inactive"].includes(raw.status)) throw invalidReadResponse();
      const openingBalanceCents = requireCents(raw.opening_balance_cents, "opening_balance_cents");
      if (openingBalanceCents < 0n) throw invalidReadResponse();
      return { ...raw, opening_balance_cents: openingBalanceCents };
    }

    async function listBankAccounts(filters, signal) {
      const company_id = requireUuid(filters?.company_id, "Empresa");
      const offset = filters.offset ?? 0;
      const query = { company_id, limit: filters.limit, offset: filters.offset };
      if (filters.status) query.status = filters.status;
      const payload = await privateRead("/v1/finance/bank-accounts", query,
        readCentsJSON, signal);
      if (!Array.isArray(payload?.items) ||
          (payload.next_offset != null && (!Number.isSafeInteger(payload.next_offset) ||
            payload.next_offset <= offset))) throw invalidReadResponse();
      return {
        items: payload.items.map(bankAccountFrom),
        next_offset: payload.next_offset ?? null,
      };
    }

    async function createBankAccount(body, key) {
      const fields = body || {};
      const payload = {
        company_id: requireUuid(fields.company_id, "company_id"),
        name: String(fields.name ?? ""),
        kind: fields.kind,
        opening_balance_cents: wireCents(fields.opening_balance_cents, "opening_balance_cents", {
          max: MAX_FINANCE_AMOUNT_CENTS,
        }),
        opening_balance_at: fields.opening_balance_at,
      };
      for (const field of ["bank_code", "branch", "account_number"]) {
        const value = fields[field];
        if (value !== undefined && value !== null && String(value).trim() !== "") {
          payload[field] = String(value).trim();
        }
      }
      const result = await privateWrite("/v1/finance/bank-accounts", payload,
        idempotencyHeaders(key), "POST", readCentsJSON);
      if (!result?.id) throw invalidReadResponse();
      return result;
    }

    function reclassifyTitle(id, body, key) {
      return privateWrite("/v1/finance/titles/" + requireId(id, "Título") + "/category",
        body, idempotencyHeaders(key), "PATCH", readCentsJSON);
    }

    async function listInstallments({ due_from, due_to, status, direction, company_id, cursor, limit } = {}, signal) {
      const payload = await privateRead("/v1/finance/installments", {
        due_from, due_to, status, direction, company_id, cursor, limit,
      }, readCentsJSON, signal);
      if (!Array.isArray(payload?.items) ||
          payload.items.some((item) => !item?.id || !item.title_id ||
            typeof item.amount_cents !== "bigint" || typeof item.paid_cents !== "bigint" ||
            typeof item.balance_cents !== "bigint") ||
          (payload.next_cursor !== undefined && typeof payload.next_cursor !== "string")) {
        throw invalidReadResponse();
      }
      return { items: payload.items, nextCursor: payload.next_cursor || null };
    }

    async function listPayments(filters, signal) {
      const { paid_from, paid_to, method, direction, company_id, cursor } = filters;
      const payload = await privateRead("/v1/finance/payments", {
        paid_from, paid_to, method, direction, company_id, cursor,
      }, readCentsJSON, signal);
      if (!Array.isArray(payload?.items) ||
          payload.items.some((item) => typeof item?.amount_cents !== "bigint" || !item.id) ||
          (payload.next_cursor !== undefined && typeof payload.next_cursor !== "string")) {
        throw invalidReadResponse();
      }
      return { items: payload.items, nextCursor: payload.next_cursor || null };
    }

    async function exportPayments(filters, signal) {
      if (mode !== "bearer") throw normalizeError(null, 401);
      const { paid_from, paid_to, method, direction, company_id } = filters;
      return request("/v1/finance/payments/export.csv", {
        query: { paid_from, paid_to, method, direction, company_id },
        privateRead: true,
        signal,
        async readResponse(response) {
          const filename = response.headers.get("Content-Disposition")
            ?.match(/^attachment; filename="(pagamentos-\d{4}-\d{2}-\d{2}\.csv)"$/i)?.[1];
          if (response.status !== 200 || !filename ||
              !/^text\/csv(?:;|$)/i.test(response.headers.get("Content-Type") || "")) {
            throw invalidReadResponse();
          }
          try {
            const blob = await response.blob();
            if (!blob.size) throw invalidReadResponse();
            return { blob, filename, generatedAt: response.headers.get("X-Export-Generated-At") };
          } catch (cause) {
            const error = new Error("Download interrompido.", { cause });
            error.code = "DOWNLOAD_INTERRUPTED";
            throw error;
          }
        },
      });
    }

    async function reversePayment(id, { reason_code, note }, key) {
      const result = await privateWrite("/v1/finance/payments/" + requireId(id, "Pagamento") + "/reversal",
        { reason_code, note }, idempotencyHeaders(key));
      if (result.payment_id !== id || !result.reversal_id || !Number.isFinite(Date.parse(result.reversed_at))) {
        throw invalidReadResponse();
      }
      return result;
    }

    async function getPayment(id, signal) {
      const payload = await privateRead("/v1/finance/payments/" + requireId(id, "Pagamento"), undefined, readCentsJSON, signal);
      if (payload?.id !== id || typeof payload.amount_cents !== "bigint") throw invalidReadResponse();
      return payload;
    }

    // --- FIN-02A: caixa (sessões, movimentos, fechamento) ---
    //
    // Contrato: internal/modules/finance/cash_session_http.go. Dinheiro trafega
    // como inteiro em centavos; aqui cada campo `*_cents` é preservado como
    // BigInt (mesmo motivo de readTitleJSON: não perder precisão de int64).
    // Toda escrita exige Idempotency-Key — sem ela o backend responde 400.
    async function readCentsJSON(response) {
      return JSON.parse(await response.text(), (key, value, context) => {
        if (!/_cents$/.test(key) || typeof value !== "number") return value;
        if (/^-?\d+$/.test(context?.source || "")) return BigInt(context.source);
        return Number.isSafeInteger(value) ? BigInt(value) : value;
      });
    }

    function requireCents(value, field, { nullable = false } = {}) {
      if (value === null || value === undefined) {
        if (nullable) return null;
        throw invalidReadResponse();
      }
      if (typeof value === "bigint") return value;
      if (typeof value === "number" && Number.isInteger(value)) return BigInt(value);
      throw invalidReadResponse();
    }

    function cashSessionFrom(raw) {
      raw = raw || {};
      return {
        id: raw.id,
        userId: raw.user_id || null,
        pointId: raw.point_id,
        openedByName: typeof raw.opened_by_name === "string" ? raw.opened_by_name.trim() || null : null,
        openedAt: raw.opened_at || null,
        closedAt: raw.closed_at || null,
        openingAmountCents: requireCents(raw.opening_amount_cents, "opening_amount_cents"),
        status: raw.status || "",
        expectedAmountCents: requireCents(raw.expected_amount_cents, "expected_amount_cents", { nullable: true }),
        countedAmountCents: requireCents(raw.counted_amount_cents, "counted_amount_cents", { nullable: true }),
        differenceAmountCents: requireCents(raw.difference_amount_cents, "difference_amount_cents", { nullable: true }),
        closedBy: raw.closed_by || null,
        note: raw.note || "",
        // Sessão aberta com fechamento acima da tolerância: o pedido de
        // aprovação fica vinculado e é o que a tela consulta para mostrar o
        // desfecho (pendente/aprovado/rejeitado) e concluir o fechamento.
        requiresApproval: raw.requires_approval === true,
        approvalId: raw.approval_id || null,
      };
    }

    function cashMovementFrom(raw) {
      raw = raw || {};
      return {
        id: raw.id,
        sessionId: raw.session_id,
        kind: raw.kind || "",
        amountCents: requireCents(raw.amount_cents, "amount_cents"),
        reason: raw.reason || "",
        occurredAt: raw.occurred_at || null,
      };
    }

    function wireCents(value, field, { positive = false, max = Number.MAX_SAFE_INTEGER } = {}) {
      let cents;
      if (typeof value === "bigint") {
        if (value > BigInt(max) || value > BigInt(Number.MAX_SAFE_INTEGER)) throw invalidAmountError(field);
        cents = Number(value);
      } else if (typeof value === "number" && Number.isSafeInteger(value)) {
        if (value > max) throw invalidAmountError(field);
        cents = value;
      } else {
        throw invalidAmountError(field);
      }
      if (cents < 0 || (positive && cents === 0)) throw invalidAmountError(field);
      return cents;
    }

    function invalidAmountError(field) {
      const err = new Error(field + " inválido.");
      err.code = "VALIDATION_ERROR";
      err.status = 400;
      return err;
    }

    function idempotencyHeaders(key) {
      const normalized = String(key || "").trim();
      if (!normalized) throw invalidAmountError("Idempotency-Key");
      return { "Idempotency-Key": normalized };
    }

    // Escrita autenticada: as rotas de caixa não existem no modo dev.
    function privateWrite(path, body, headers, method = "POST", readJSON) {
      if (mode !== "bearer") throw normalizeError(null, 401);
      return request(path, { method, body, headers, privateRead: true, readJSON });
    }

    async function listCashSessions({ status, cursor, limit, signal } = {}) {
      const payload = await privateRead("/v1/finance/cash-sessions", {
        status, cursor, limit: limit || 50,
      }, readCentsJSON, signal);
      if (!Array.isArray(payload?.items) ||
          (payload.next_cursor != null && typeof payload.next_cursor !== "string")) {
        throw invalidReadResponse();
      }
      return { items: payload.items.map(cashSessionFrom), nextCursor: payload.next_cursor || null };
    }

    // GET /v1/finance/cash-sessions/{id} responde a reconciliação completa
    // (mesmo handler de /reconciliation): esperado, entradas, saídas e baixas
    // por meio de pagamento.
    async function getCashSession(id, signal) {
      const safeId = requireId(id, "Sessão de caixa");
      const payload = await privateRead("/v1/finance/cash-sessions/" + safeId, undefined, readCentsJSON, signal);
      const session = cashSessionFrom(payload);
      const byMethod = {};
      const raw = payload && payload.payments_by_method_cents;
      if (raw && typeof raw === "object" && !Array.isArray(raw)) {
        for (const [method, value] of Object.entries(raw)) {
          byMethod[method] = requireCents(value, "payments_by_method_cents", { nullable: true });
        }
      }
      return {
        ...session,
        expectedAmountCents: requireCents(payload?.expected_amount_cents, "expected_amount_cents"),
        movementInCents: requireCents(payload?.movement_in_cents, "movement_in_cents"),
        movementOutCents: requireCents(payload?.movement_out_cents, "movement_out_cents"),
        paymentsByMethodCents: byMethod,
      };
    }

    async function listCashMovements(id, { limit } = {}) {
      const safeId = requireId(id, "Sessão de caixa");
      const payload = await privateRead(
        "/v1/finance/cash-sessions/" + safeId + "/movements", { limit }, readCentsJSON);
      if (!Array.isArray(payload?.items)) throw invalidReadResponse();
      return payload.items.map(cashMovementFrom);
    }

    async function listCashPoints({ signal } = {}) {
      const payload = await privateRead("/v1/finance/cash-points", undefined, undefined, signal);
      if (!Array.isArray(payload?.items)) throw invalidReadResponse();
      return payload.items;
    }

    function createCashPoint({ code, name }) {
      return privateWrite("/v1/finance/cash-points", { code, name, status: "active" });
    }

    function updateCashPointStatus(id, { status, expected_version }) {
      return privateWrite("/v1/finance/cash-points/" + requireId(id, "Ponto de caixa"),
        { status, expected_version }, undefined, "PATCH");
    }

    async function openCashSession({ pointId, openingAmountCents, idempotencyKey } = {}) {
      const id = String(pointId || "").trim();
      requireId(id, "Ponto de caixa");
      const payload = await privateWrite(
        "/v1/finance/cash-sessions",
        { point_id: id, opening_amount_cents: wireCents(openingAmountCents, "opening_amount_cents") },
        idempotencyHeaders(idempotencyKey),
      );
      return cashSessionFrom(payload);
    }

    async function closeCashSession(id, { countedAmountCents, expectedAmountCents, note, idempotencyKey, approvalId } = {}) {
      const safeId = requireId(id, "Sessão de caixa");
      const body = { counted_amount_cents: wireCents(countedAmountCents, "counted_amount_cents") };
      if (note) body.note = String(note);
      if (approvalId) body.approval_id = String(approvalId);
      else if (expectedAmountCents != null) {
        body.expected_amount_cents = wireCents(expectedAmountCents, "expected_amount_cents");
      }
      const payload = await privateWrite(
        "/v1/finance/cash-sessions/" + safeId + "/close", body, idempotencyHeaders(idempotencyKey));
      return cashSessionFrom(payload);
    }

    async function recordCashMovement({ sessionId, kind, amountCents, reason, idempotencyKey } = {}) {
      if (kind !== "in" && kind !== "out") throw invalidAmountError("kind");
      const body = {
        session_id: String(sessionId || "").trim(),
        kind,
        amount_cents: wireCents(amountCents, "amount_cents", { positive: true }),
        reason: String(reason || "").trim(),
      };
      if (!body.session_id) throw invalidAmountError("session_id");
      if (!body.reason) throw invalidAmountError("reason");
      const payload = await privateWrite("/v1/finance/cash-movements", body, idempotencyHeaders(idempotencyKey));
      return cashMovementFrom(payload);
    }

    // --- #277: lote de tesouraria (somente online; nada vai para fila) ---
    //
    // Contrato: internal/modules/finance/cash_batch_http.go. Contagem cega:
    // `expected/counted/difference` só existem quando o servidor os devolve;
    // aqui ausência vira null (nunca zero) para a tela não inventar valor.
    function optionalCents(value, field) {
      return value === undefined ? null : requireCents(value, field, { nullable: true });
    }

    function cashBatchFrom(raw) {
      if (!raw || typeof raw !== "object" || typeof raw.id !== "string" || typeof raw.status !== "string" ||
          !Number.isSafeInteger(raw.version) || !Array.isArray(raw.items) || !Array.isArray(raw.methods)) {
        throw invalidReadResponse();
      }
      return {
        id: raw.id,
        companyId: raw.company_id || null,
        destinationSessionId: raw.destination_session_id || null,
        status: raw.status,
        version: raw.version,
        requiresApproval: raw.requires_approval === true,
        approvalId: raw.approval_id || null,
        toleranceAppliedCents: optionalCents(raw.tolerance_applied_cents, "tolerance_applied_cents"),
        toleranceAppliedLevel: typeof raw.tolerance_applied_level === "string" ? raw.tolerance_applied_level : null,
        note: raw.note || "",
        closedAt: raw.closed_at || null,
        importedAt: raw.imported_at || null,
        counting: raw.counting !== false,
        crossCompanyHistoricalCount: Number.isSafeInteger(raw.cross_company_historical_count)
          ? raw.cross_company_historical_count : 0,
        expectedCents: optionalCents(raw.expected_amount_cents, "expected_amount_cents"),
        countedCents: optionalCents(raw.counted_amount_cents, "counted_amount_cents"),
        differenceCents: optionalCents(raw.difference_amount_cents, "difference_amount_cents"),
        items: raw.items.map((item) => ({
          sessionId: item.session_id,
          justification: item.justification || "",
          releasedAt: item.released_at || null,
          expectedCents: optionalCents(item.expected_amount_cents, "expected_amount_cents"),
          countedCents: optionalCents(item.counted_amount_cents, "counted_amount_cents"),
          differenceCents: optionalCents(item.difference_amount_cents, "difference_amount_cents"),
        })),
        methods: raw.methods.map((method) => ({
          method: method.method,
          justification: method.justification || "",
          counted: method.status === "counted",
          expectedCents: optionalCents(method.expected_amount_cents, "expected_amount_cents"),
          countedCents: optionalCents(method.counted_amount_cents, "counted_amount_cents"),
          differenceCents: optionalCents(method.difference_amount_cents, "difference_amount_cents"),
        })),
      };
    }

    function requireVersion(value) {
      if (!Number.isSafeInteger(value) || value < 1) throw invalidAmountError("expected_version");
      return value;
    }

    async function listCashBatches({ status, limit, signal } = {}) {
      const payload = await privateRead("/v1/finance/cash-batches", { status, limit: limit || 100 }, readCentsJSON, signal);
      if (!Array.isArray(payload?.items)) throw invalidReadResponse();
      return payload.items.map(cashBatchFrom);
    }

    async function getCashBatch(id, signal) {
      const payload = await privateRead("/v1/finance/cash-batches/" + requireId(id, "Lote"), undefined, readCentsJSON, signal);
      return cashBatchFrom(payload);
    }

    async function createCashBatch({ sessionIds, destinationSessionId, idempotencyKey } = {}) {
      if (!Array.isArray(sessionIds) || !sessionIds.length) throw invalidAmountError("session_ids");
      const body = { session_ids: sessionIds.map((id) => String(id)) };
      if (destinationSessionId) body.destination_session_id = String(destinationSessionId);
      const payload = await privateWrite("/v1/finance/cash-batches", body, idempotencyHeaders(idempotencyKey), "POST", readCentsJSON);
      return cashBatchFrom(payload);
    }

    async function addCashBatchSession(id, { sessionId, expectedVersion } = {}) {
      const payload = await privateWrite("/v1/finance/cash-batches/" + requireId(id, "Lote") + "/sessions",
        { session_id: requireId(sessionId, "Sessão de caixa") && String(sessionId), expected_version: requireVersion(expectedVersion) },
        undefined, "POST", readCentsJSON);
      return cashBatchFrom(payload);
    }

    async function releaseCashBatchSession(id, sessionId, { expectedVersion } = {}) {
      const payload = await privateWrite(
        "/v1/finance/cash-batches/" + requireId(id, "Lote") + "/sessions/" + requireId(sessionId, "Sessão de caixa") + "/release",
        { expected_version: requireVersion(expectedVersion) }, undefined, "POST", readCentsJSON);
      return cashBatchFrom(payload);
    }

    // Incremental: methods/items levam só o que mudou nesta chamada.
    async function countCashBatch(id, { expectedVersion, methods = [], items = [] } = {}) {
      const payload = await privateWrite("/v1/finance/cash-batches/" + requireId(id, "Lote") + "/count", {
        expected_version: requireVersion(expectedVersion),
        methods: methods.map((m) => {
          const entry = { method: String(m.method), counted_amount_cents: wireCents(m.countedCents, "counted_amount_cents") };
          if (m.justification) entry.justification = String(m.justification);
          return entry;
        }),
        items: items.map((i) => ({ session_id: String(i.sessionId), justification: String(i.justification) })),
      }, undefined, "POST", readCentsJSON);
      return cashBatchFrom(payload);
    }

    async function closeCashBatch(id, { expectedVersion } = {}) {
      const payload = await privateWrite("/v1/finance/cash-batches/" + requireId(id, "Lote") + "/close",
        { expected_version: requireVersion(expectedVersion) }, undefined, "POST", readCentsJSON);
      return cashBatchFrom(payload);
    }

    async function cancelCashBatch(id, { expectedVersion } = {}) {
      const payload = await privateWrite("/v1/finance/cash-batches/" + requireId(id, "Lote") + "/cancel",
        { expected_version: requireVersion(expectedVersion) }, undefined, "POST", readCentsJSON);
      return cashBatchFrom(payload);
    }

    async function importCashBatch(id, { destinationSessionId } = {}) {
      const body = destinationSessionId ? { destination_session_id: String(destinationSessionId) } : {};
      const payload = await privateWrite("/v1/finance/cash-batches/" + requireId(id, "Lote") + "/import",
        body, undefined, "POST", readCentsJSON);
      return cashBatchFrom(payload);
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
        throw normalizeError(payload, response.status, response.headers);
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

    function completeActivation(token, password, companyId) {
      const body = { token, password };
      if (companyId) body.companyId = companyId;
      return authRequest("/v1/auth/bootstrap/complete", { body });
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
      completeActivation,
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
      listInstallments,
      listCategories,
      createCategory,
      updateCategory,
      reclassifyTitle,
      listCostCenters,
      getTitleCostCenterHistory,
      reclassifyTitleCostCenter,
      listBankAccounts,
      createBankAccount,
      listPayments,
      exportPayments,
      getPayment,
      reversePayment,
      getTitle,
      listTitleInstallments: (id) => listTitleItems(id, "installments"),
      listTitleSettlements: (id, query) => listTitleItems(id, "settlements", query),
      listApprovals,
      decideApproval,
      getApproval,
      previewSettlement,
      settleInstallment,
      listCompanies,
      listCashSessions,
      getCashSession,
      listCashMovements,
      listCashPoints,
      createCashPoint,
      updateCashPointStatus,
      openCashSession,
      closeCashSession,
      recordCashMovement,
      listCashBatches,
      getCashBatch,
      createCashBatch,
      addCashBatchSession,
      releaseCashBatchSession,
      countCashBatch,
      closeCashBatch,
      cancelCashBatch,
      importCashBatch,
    };
  }

  return { createClientAPI };
});
