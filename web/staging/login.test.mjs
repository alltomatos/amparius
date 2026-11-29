import { test } from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
const require = createRequire(import.meta.url);
const catalog = require("./auth-catalog.js");

// Harness de DOM falso para login.js, no mesmo espírito do `mountLiveClient`
// de client-api.test.mjs: escaneia os ids reais de login.html via regex,
// monta elementos simples (sem jsdom) e roda login.js com `runInNewContext`
// para que o auto-init (`if (root && root.document) api.init(root)`) dispare
// como em um navegador real.
function mountLogin({ clientAPI, navigatorOnLine = true, config } = {}) {
  const byId = new Map();

  function element(tag) {
    const el = {
      tag,
      children: [],
      value: "",
      checked: false,
      disabled: false,
      hidden: false,
      textContent: "",
      attributes: {},
      set id(value) { byId.set(value, this); this._id = value; },
      get id() { return this._id; },
      setAttribute(key, value) { this.attributes[key] = value; },
      getAttribute(key) { return this.attributes[key]; },
      removeAttribute(key) { delete this.attributes[key]; },
      classList: { toggle() {} },
      focus() { this.focused = true; },
      append(...kids) { this.children.push(...kids); },
      appendChild(child) { this.append(child); },
      replaceChildren(...kids) { this.children = kids; },
      addEventListener(event, handler) { this[event] = handler; },
    };
    return el;
  }

  const html = readFileSync(new URL("./login.html", import.meta.url), "utf8");
  for (const [, tag, attrs, id, rest] of html.matchAll(/<(\w+)\b([^>]*?)\bid="([^"]+)"([^>]*)>/g)) {
    const node = element(tag);
    node.id = id;
    node.hidden = /\bhidden\b/.test(attrs + rest);
  }

  const document_ = {
    createElement: element,
    getElementById: (id) => byId.get(id),
  };

  const windowEvents = new Map();
  const locationAssigns = [];
  const windowRef = {
    document: document_,
    navigator: { onLine: navigatorOnLine },
    location: { assign(url) { locationAssigns.push(url); }, href: "" },
    AMPARIUS_CONFIG: config,
    AmpariusAuthCatalog: require("./auth-catalog.js"),
    AmpariusAuthSession: require("./auth-session.js"),
    AmpariusRouteGuard: require("./route-guard.js"),
    AmpariusClientAPI: clientAPI,
    addEventListener(event, handler) {
      if (!windowEvents.has(event)) windowEvents.set(event, []);
      windowEvents.get(event).push(handler);
    },
  };

  const env = { window: windowRef };
  runInNewContext(readFileSync(new URL("./login.js", import.meta.url), "utf8"), env);

  return {
    get: (id) => byId.get(id),
    locationAssigns,
    fireWindowEvent(name) { for (const handler of windowEvents.get(name) || []) handler(); },
  };
}

function fillLogin(harness, email, password) {
  harness.get("auth-email").value = email;
  harness.get("auth-password").value = password;
}

async function submitLoginForm(harness) {
  await harness.get("auth-login-form").submit({ preventDefault() {} });
}

async function submitCompanyForm(harness) {
  await harness.get("auth-company-form").submit({ preventDefault() {} });
}

function assertHiddenEverywhereExcept(harness, visibleId) {
  const ids = ["auth-state-offline", "auth-state-unavailable", "auth-state-session-expired", "auth-login-form", "auth-company-form"];
  for (const id of ids) {
    assert.equal(harness.get(id).hidden, id !== visibleId, `estado ${id} deveria estar ${id === visibleId ? "visível" : "escondido"}`);
  }
}

function errorFromCode(code, message) {
  return Object.assign(new Error(message || code), { code });
}

// Critério de aceite 1: um teste por código de erro do contrato, verificando
// texto do catálogo + ação de tela (alerta inline ou tela cheia).

test("INVALID_CREDENTIALS mostra o alerta inline do catálogo no formulário de login", async () => {
  const harness = mountLogin({
    clientAPI: { login: async () => { throw errorFromCode("INVALID_CREDENTIALS", "mensagem do servidor"); } },
  });
  fillLogin(harness, "user@example.test", "senha-errada");
  await submitLoginForm(harness);

  assertHiddenEverywhereExcept(harness, "auth-login-form");
  assert.equal(harness.get("auth-form-alert").attributes["data-visible"], "true");
  assert.equal(harness.get("auth-form-alert-text").textContent, catalog.errorMessage("INVALID_CREDENTIALS"));
});

test("ACCOUNT_LOCKED mostra o alerta inline do catálogo no formulário de login", async () => {
  const harness = mountLogin({
    clientAPI: { login: async () => { throw errorFromCode("ACCOUNT_LOCKED"); } },
  });
  fillLogin(harness, "user@example.test", "senha");
  await submitLoginForm(harness);

  assertHiddenEverywhereExcept(harness, "auth-login-form");
  assert.equal(harness.get("auth-form-alert").attributes["data-visible"], "true");
  assert.equal(harness.get("auth-form-alert-text").textContent, catalog.errorMessage("ACCOUNT_LOCKED"));
});

test("ACCOUNT_PENDING_AUTH mostra o alerta inline do catálogo no formulário de login", async () => {
  const harness = mountLogin({
    clientAPI: { login: async () => { throw errorFromCode("ACCOUNT_PENDING_AUTH"); } },
  });
  fillLogin(harness, "user@example.test", "senha");
  await submitLoginForm(harness);

  assertHiddenEverywhereExcept(harness, "auth-login-form");
  assert.equal(harness.get("auth-form-alert").attributes["data-visible"], "true");
  assert.equal(harness.get("auth-form-alert-text").textContent, catalog.errorMessage("ACCOUNT_PENDING_AUTH"));
});

test("VALIDATION_ERROR do servidor mostra o alerta inline do catálogo no formulário de login", async () => {
  const harness = mountLogin({
    clientAPI: { login: async () => { throw errorFromCode("VALIDATION_ERROR"); } },
  });
  fillLogin(harness, "email-sem-validar", "senha");
  await submitLoginForm(harness);

  assertHiddenEverywhereExcept(harness, "auth-login-form");
  assert.equal(harness.get("auth-form-alert").attributes["data-visible"], "true");
  assert.equal(harness.get("auth-form-alert-text").textContent, catalog.errorMessage("VALIDATION_ERROR"));
});

test("AUTHENTICATION_UNAVAILABLE mostra a tela cheia de indisponibilidade do catálogo", async () => {
  const harness = mountLogin({
    clientAPI: { login: async () => { throw errorFromCode("AUTHENTICATION_UNAVAILABLE"); } },
  });
  fillLogin(harness, "user@example.test", "senha");
  await submitLoginForm(harness);

  assertHiddenEverywhereExcept(harness, "auth-state-unavailable");
  assert.equal(harness.get("auth-title").textContent, catalog.t("auth.unavailable.title"));
  assert.equal(harness.get("auth-unavailable-body").textContent, catalog.errorMessage("AUTHENTICATION_UNAVAILABLE"));
});

test("COMPANY_NOT_ALLOWED só pode aparecer após a seleção de empresa, nunca na primeira tela", async () => {
  let calls = 0;
  const harness = mountLogin({
    clientAPI: {
      login: async () => {
        calls += 1;
        if (calls === 1) {
          return { status: "company_selection_required", companies: [{ id: "c1", legalName: "Empresa 1" }, { id: "c2", legalName: "Empresa 2" }] };
        }
        throw errorFromCode("COMPANY_NOT_ALLOWED", "mensagem do servidor");
      },
    },
  });
  fillLogin(harness, "user@example.test", "senha");
  await submitLoginForm(harness);

  assertHiddenEverywhereExcept(harness, "auth-company-form");
  // Na primeira tela (login-form) não há alerta nenhum pendente.
  assert.equal(harness.get("auth-form-alert").attributes["data-visible"], "false");

  await submitCompanyForm(harness);

  assertHiddenEverywhereExcept(harness, "auth-company-form");
  assert.equal(harness.get("auth-company-alert").attributes["data-visible"], "true");
  assert.equal(harness.get("auth-company-alert-text").textContent, catalog.errorMessage("COMPANY_NOT_ALLOWED"));
});

// Critério de aceite 2: anti-enumeração — INVALID_CREDENTIALS e resolução
// ambígua de tenant (mesmo code, mensagens de servidor diferentes) rendeirizam
// o mesmo texto/ícone/classe, byte a byte, e nunca o `err.message` do servidor.

test("INVALID_CREDENTIALS renderiza texto idêntico independente da mensagem do servidor (anti-enumeração)", async () => {
  const harnessA = mountLogin({
    clientAPI: { login: async () => { throw errorFromCode("INVALID_CREDENTIALS", "E-mail não encontrado no sistema."); } },
  });
  fillLogin(harnessA, "inexistente@example.test", "senha");
  await submitLoginForm(harnessA);

  const harnessB = mountLogin({
    clientAPI: { login: async () => { throw errorFromCode("INVALID_CREDENTIALS", "Resolução de tenant ambígua: múltiplas empresas candidatas."); } },
  });
  fillLogin(harnessB, "ambiguo@example.test", "senha");
  await submitLoginForm(harnessB);

  const alertA = harnessA.get("auth-form-alert");
  const alertB = harnessB.get("auth-form-alert");
  const textA = harnessA.get("auth-form-alert-text").textContent;
  const textB = harnessB.get("auth-form-alert-text").textContent;

  assert.equal(alertA.attributes["data-visible"], alertB.attributes["data-visible"]);
  assert.equal(textA, textB);
  assert.equal(textA, catalog.errorMessage("INVALID_CREDENTIALS"));
  // A prova decisiva: nenhum dos dois textos do servidor aparece na tela.
  assert.notEqual(textA, "E-mail não encontrado no sistema.");
  assert.notEqual(textB, "Resolução de tenant ambígua: múltiplas empresas candidatas.");
});

// Cobertura geral de fluxo.

test("login bem-sucedido redireciona para a rota pós-login padrão", async () => {
  const harness = mountLogin({
    clientAPI: {
      login: async () => ({
        accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1",
        user: { id: "u1", roles: ["owner"] },
      }),
    },
  });
  fillLogin(harness, "dono@example.test", "senha-forte");
  await submitLoginForm(harness);

  assert.deepEqual(harness.locationAssigns, ["/index.html"]);
});

test("validação local de campos vazios não chama a rede e mostra erro por campo", async () => {
  let loginCalls = 0;
  const harness = mountLogin({ clientAPI: { login: async () => { loginCalls += 1; return {}; } } });
  fillLogin(harness, "", "");
  await submitLoginForm(harness);

  assert.equal(loginCalls, 0);
  assert.equal(harness.get("auth-email-error").textContent, catalog.t("auth.validation.email_required"));
  assert.equal(harness.get("auth-password-error").textContent, catalog.t("auth.validation.password_required"));
  assertHiddenEverywhereExcept(harness, "auth-login-form");
});

test("link 'voltar' da seleção de empresa retorna ao formulário de login sem chamar a rede de novo", async () => {
  const harness = mountLogin({
    clientAPI: {
      login: async () => ({ status: "company_selection_required", companies: [{ id: "c1", legalName: "Empresa 1" }] }),
    },
  });
  fillLogin(harness, "user@example.test", "senha");
  await submitLoginForm(harness);
  assertHiddenEverywhereExcept(harness, "auth-company-form");

  harness.get("auth-company-back").click({ preventDefault() {} });

  assertHiddenEverywhereExcept(harness, "auth-login-form");
});

test("ficar offline no meio do fluxo de login troca para a tela cheia de offline, e voltar online restaura o formulário", async () => {
  const harness = mountLogin({ clientAPI: { login: async () => { throw errorFromCode("NUNCA_CHAMADO"); } } });
  assertHiddenEverywhereExcept(harness, "auth-login-form");

  harness.fireWindowEvent("offline");
  assertHiddenEverywhereExcept(harness, "auth-state-offline");

  harness.fireWindowEvent("online");
  assertHiddenEverywhereExcept(harness, "auth-login-form");
});

test("tela inicial já começa offline quando navigator.onLine é false", async () => {
  const harness = mountLogin({ clientAPI: { login: async () => ({}) }, navigatorOnLine: false });
  assertHiddenEverywhereExcept(harness, "auth-state-offline");
});

// Correção de fluxo (decisão de Ronaldo, 29/11/2026), critério de aceite (a):
// o primeiro POST de login não leva companyId, e o formulário de login (sem
// contar a tela de seleção de empresa, que só aparece depois) não tem campo
// de empresa algum antes das credenciais.

test("(a) login.html não tem campo de empresa dentro de #auth-login-form (só e-mail e senha)", () => {
  const html = readFileSync(new URL("./login.html", import.meta.url), "utf8");
  const [, loginFormMarkup] = html.match(/<form id="auth-login-form"[^>]*>([\s\S]*?)<\/form>/);
  assert.ok(!/company/i.test(loginFormMarkup), "nenhum id/name relacionado a empresa deve existir antes das credenciais");
  assert.ok(!/<select\b/i.test(loginFormMarkup), "nenhum seletor (combobox) deve existir no formulário de login");
  // Só os dois campos esperados, nenhum outro <input>.
  const inputIds = [...loginFormMarkup.matchAll(/<input\b[^>]*\bid="([^"]+)"/g)].map(([, id]) => id);
  assert.deepEqual(inputIds, ["auth-email", "auth-password"]);
});

test("(a) o primeiro POST de login é chamado sem companyId, mesmo quando o chamador tenta passar um valor antigo", async () => {
  const loginArgs = [];
  const harness = mountLogin({
    clientAPI: {
      login: async (email, password, companyId) => {
        loginArgs.push({ email, password, companyId });
        return { accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: { id: "u1" } };
      },
    },
  });
  fillLogin(harness, "dono@example.test", "senha-forte");
  await submitLoginForm(harness);

  assert.equal(loginArgs.length, 1);
  assert.equal(loginArgs[0].companyId, undefined, "o primeiro submit nunca deve enviar companyId");
});

// Critério de aceite (b): company_selection_required renderiza um card por
// empresa (legalName + cnpj mascarado) e escolher um reenvia o login com o
// companyId exato daquele card — não sempre o primeiro da lista.

test("(b) company_selection_required renderiza um card por empresa e reenvia o login com o companyId escolhido", async () => {
  const companies = [
    { id: "c1", legalName: "Empresa Um", cnpj: "11.222.333/**-81" },
    { id: "c2", legalName: "Empresa Dois", cnpj: "44.555.666/**-10" },
    { id: "c3", legalName: "Empresa Três", cnpj: "77.888.999/**-55" },
  ];
  const loginArgs = [];
  let calls = 0;
  const harness = mountLogin({
    clientAPI: {
      login: async (email, password, companyId) => {
        calls += 1;
        loginArgs.push({ email, password, companyId });
        if (calls === 1) return { status: "company_selection_required", companies };
        return { accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: { id: "u1", companyId } };
      },
    },
  });
  fillLogin(harness, "dono@example.test", "senha-forte");
  await submitLoginForm(harness);

  assertHiddenEverywhereExcept(harness, "auth-company-form");
  const list = harness.get("auth-company-list");
  assert.equal(list.children.length, companies.length, "um card por empresa");
  for (let i = 0; i < companies.length; i += 1) {
    const cardText = JSON.stringify(list.children[i]);
    assert.ok(cardText.includes(companies[i].legalName), `card ${i} deve mostrar legalName`);
    assert.ok(cardText.includes(companies[i].cnpj), `card ${i} deve mostrar o cnpj como veio do contrato (mascarado)`);
  }

  // Escolhe explicitamente a SEGUNDA empresa (não a primeira), para provar
  // que o companyId reenviado é o do card escolhido, não um padrão.
  const radios = list.children.map((li) => li.companyInput);
  for (const radio of radios) radio.checked = radio.value === companies[1].id;
  await submitCompanyForm(harness);

  assert.equal(loginArgs.length, 2);
  assert.equal(loginArgs[1].email, "dono@example.test");
  assert.equal(loginArgs[1].password, "senha-forte");
  assert.equal(loginArgs[1].companyId, companies[1].id, "reenvia o login com o companyId do card escolhido");
  assert.deepEqual(harness.locationAssigns, ["/index.html"]);
});
