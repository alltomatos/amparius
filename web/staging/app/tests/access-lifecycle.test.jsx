import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";
import AccessAdmin from "@/modules/configuracoes/AccessAdmin.jsx";
import { Language } from "@/i18n.js";
import { resetQueryClientForTests } from "@/tenant/query.js";

beforeEach(resetQueryClientForTests);
const group = { id: "staff", code: "staff", name: "Atendimento", version: 3 };
const account = { id: "account", name: "Pessoa Exemplo", email: "example@example.test", version: 7 };
const token = "test." + btoa(JSON.stringify({ tenant_id: "tenant", company_id: "company", sub: "admin" })) + ".test";
const reply = (status, payload) => new Response(payload ? JSON.stringify(payload) : null, { status });
const link = { groupId: group.id, groupName: group.name, companyId: "company" };

function setup({ status = "active", tab = "usuarios", groups = [link], locale, detailStatus = 200, actorScope = "global", selectableStatus = 200, selectableResponse,
  targetScope = { scope: "restricted", companyIds: ["company"] }, write = () => reply(200, {}) } = {}) {
  const operator = { financeCompanyIds: ["company"], id: "admin", companyId: "company", effectivePermissions:
    ["group:read", "group:write", "user:read", "user:write", "user_group:read", "user_group:write"].map(p => "identity." + p) };
  const fetchImpl = vi.fn((url, req) => {
    if (req.method !== "GET") return write(url, req);
    if (url.endsWith("/selectable-companies")) return selectableResponse ?? reply(selectableStatus, { items: [
      { id: "company", name: "Empresa A", document: "11" },
      { id: "other", name: "Empresa B", document: "22" },
    ] });
    if (url.endsWith("/admin/finance-scope")) return reply(200, { scope: actorScope, companyIds: [] });
    if (url.endsWith("/account/finance-scope")) return reply(200, targetScope);
    if (url.includes("/users?")) return reply(200, { items: [{ ...account, status }] });
    if (url === "/v1/identity/users/account") return reply(detailStatus, { ...account, status, groups });
    if (url.endsWith("/users/account/groups")) return reply(200, { items: groups });
    if (url.endsWith("/groups/staff")) return reply(200, group);
    return reply(200, { items: [group] });
  });
  const page = <AccessAdmin activeTab={tab} ctx={{ fetchImpl, apiBase: "", session: {
    getAccessToken: () => token, currentUser: () => operator,
  } }} />;
  render(locale ? <Language.Provider value={{ locale, messages: {} }}>{page}</Language.Provider> : page);
  return { user: userEvent.setup(), writes: () => fetchImpl.mock.calls.filter(([, req]) => req.method !== "GET") };
}

const actions = [
  ["Desativar usuário", "active", "usuarios", "POST", "/users/account/deactivate", 7],
  ["Reativar usuário", "disabled", "usuarios", "POST", "/users/account/reactivate", 7],
  ["Reenviar convite", "pending_auth", "usuarios", "POST", "/users/account/resend-invite"],
  ["Revogar sessões", "active", "usuarios", "POST", "/users/account/revoke-sessions"],
  ["Arquivar grupo", "active", "grupos", "POST", "/groups/staff/archive", 3],
  ["Excluir grupo", "active", "grupos", "DELETE", "/groups/staff", 3],
];

it.each(actions)("%s exige confirmação, restaura foco no Escape e envia o contrato", async (label, status, tab, method, path, version) => {
  const { user, writes } = setup({ status, tab, write: () => method === "DELETE"
    ? reply(204) : reply(200, { bootstrapToken: "codigo-ficticio" }) });
  const trigger = await screen.findByRole("button", { name: label });
  await user.click(trigger);
  let dialog = within(screen.getByRole("dialog", { name: label }));
  expect(dialog.getByRole("button", { name: "Cancelar" })).toHaveFocus();
  await user.keyboard("{Escape}");
  expect(trigger).toHaveFocus();
  expect(writes()).toHaveLength(0);
  await user.click(trigger);
  dialog = within(screen.getByRole("dialog", { name: label }));
  await user.click(dialog.getByRole("button", { name: "Confirmar" }));
  expect(writes()).toHaveLength(1);
  const [[url, req]] = writes();
  expect(url).toBe("/v1/identity" + path);
  expect(req.method).toBe(method);
  expect(req.headers["Idempotency-Key"]).toBeTruthy();
  expect(req.body).toBe(version === undefined ? undefined : JSON.stringify({ version }));
  if (label === "Reenviar convite") {
    expect(await dialog.findByLabelText("Código de ativação")).toHaveValue("codigo-ficticio");
    await user.keyboard("{Escape}");
    expect(screen.queryByDisplayValue("codigo-ficticio")).toBeNull();
  } else {
    expect(await dialog.findByText("Alteração salva.")).toBeVisible();
  }
});

it.each([
  ["pt-BR", "Reenviar convite", "Usuário sem grupo. Atribua um grupo antes de reenviar o convite."],
  ["es-419", "Reenviar invitación", "Usuario sin grupo. Asigne un grupo antes de reenviar la invitación."],
])("bloqueia o reenvio do convite do pendente sem grupo em %s", async (locale, label, reason) => {
  const { user, writes } = setup({ status: "pending_auth", groups: [], locale });
  const trigger = await screen.findByRole("button", { name: label });
  expect(trigger).toHaveAttribute("aria-disabled", "true");
  expect(trigger).toHaveAccessibleDescription(reason);
  expect(screen.getByText(reason)).toBeVisible();
  await user.click(trigger);
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(writes()).toHaveLength(0);
});

const tenantLinks = [
  { ...link, companyId: null },
  { groupId: "other", groupName: "Outro grupo" },
];

it.each([
  ["pt-BR", "Reenviar convite", "Vincule um grupo do usuário a uma empresa antes de reenviar o convite."],
  ["es-419", "Reenviar invitación", "Vincule un grupo del usuario a una empresa antes de reenviar la invitación."],
])("bloqueia o reenvio com vínculos exclusivamente globais em %s", async (locale, label, reason) => {
  const { user, writes } = setup({ status: "pending_auth", groups: tenantLinks, locale });
  const trigger = await screen.findByRole("button", { name: label });
  expect(trigger).toHaveAttribute("aria-disabled", "true");
  expect(trigger).toHaveAccessibleDescription(reason);
  expect(screen.getByText(reason)).toBeVisible();
  await user.click(trigger);
  expect(trigger).toHaveFocus();
  await user.keyboard("{Enter}");
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(writes()).toHaveLength(0);
});

it.each([
  ["quando existe vínculo com empresa", [{ ...tenantLinks[0], groupId: "global" }, link], 200],
  ["quando a consulta do detalhe falha", tenantLinks, 403],
])("permite abrir a confirmação %s", async (_, groups, detailStatus) => {
  const { user } = setup({ status: "pending_auth", groups, detailStatus });
  const trigger = await screen.findByRole("button", { name: "Reenviar convite" });
  expect(trigger).not.toHaveAttribute("aria-disabled");
  await user.click(trigger);
  expect(screen.getByRole("dialog", { name: "Reenviar convite" })).toBeVisible();
});

it("reenvia o convite do pendente que tem grupo", async () => {
  const { user, writes } = setup({ status: "pending_auth", write: () => reply(200, { bootstrapToken: "codigo-ficticio" }) });
  const trigger = await screen.findByRole("button", { name: "Reenviar convite" });
  expect(trigger).not.toHaveAttribute("aria-disabled");
  expect(trigger).not.toHaveAttribute("aria-describedby");
  await user.click(trigger);
  const dialog = within(await screen.findByRole("dialog", { name: "Reenviar convite" }));
  await user.click(dialog.getByRole("button", { name: "Confirmar" }));
  expect(writes()).toHaveLength(1);
  expect(writes()[0][0]).toBe("/v1/identity/users/account/resend-invite");
  expect(await dialog.findByLabelText("Código de ativação")).toHaveValue("codigo-ficticio");
});

it.each([
  [401, "UNAUTHENTICATED", "Sessão inválida"],
  [403, "PERMISSION_ESCALATION", "Você só pode conceder"],
  [409, "VERSION_CONFLICT", "Os dados mudaram"],
])("distingue a falha %s e exige nova confirmação depois do conflito", async (status, code, message) => {
  const { user, writes } = setup({ write: () => reply(status, { code, message: "texto interno" }) });
  await user.click(await screen.findByRole("button", { name: "Desativar usuário" }));
  const confirm = screen.getByRole("button", { name: "Confirmar" });
  await user.click(confirm);
  expect(await screen.findByRole("alert")).toHaveTextContent(message);
  expect(screen.queryByText("texto interno")).toBeNull();
  if (status === 409) {
    expect(confirm).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "Atualizar dados" }));
    expect(confirm).toBeEnabled();
    expect(writes()).toHaveLength(1);
  } else {
    await user.click(confirm);
    expect(writes()).toHaveLength(2);
    expect(writes()[0][1].headers["Idempotency-Key"]).toBe(writes()[1][1].headers["Idempotency-Key"]);
  }
});

it("cria usuário com grupo inicial e remove o código ao fechar", async () => {
  const { user, writes } = setup({ write: () => reply(201, { bootstrapToken: "codigo-unico" }) });
  await user.click(await screen.findByRole("button", { name: "Criar usuário" }));
  const dialog = within(screen.getByRole("dialog", { name: "Criar usuário" }));
  await user.type(dialog.getByLabelText("Nome"), "Pessoa Nova");
  await user.type(dialog.getByLabelText("E-mail"), "nova@example.test");
  await user.click(await dialog.findByRole("checkbox", { name: "Atendimento" }));
  await user.click(dialog.getByRole("button", { name: "Criar usuário" }));
  expect(await dialog.findByLabelText("Código de ativação")).toHaveValue("codigo-unico");
  const [[url, req]] = writes();
  expect(url).toBe("/v1/identity/users");
  expect(req.headers["Idempotency-Key"]).toBeTruthy();
  expect(JSON.parse(req.body)).toEqual({ name: "Pessoa Nova", email: "nova@example.test", financeScope: "restricted", financeCompanyIds: [],
    groups: [{ groupId: "staff", companyId: "company" }] });
  await user.keyboard("{Escape}");
  expect(screen.queryByDisplayValue("codigo-unico")).toBeNull();
});

it("adiciona vínculo e remove o vínculo listado com confirmação", async () => {
  const { user, writes } = setup();
  await user.click(await screen.findByRole("button", { name: "Gerenciar vínculos de Pessoa Exemplo" }));
  await user.selectOptions(await screen.findByLabelText("Departamento do vínculo"), "staff");
  await user.selectOptions(screen.getByLabelText("Empresa do vínculo"), "company");
  await user.click(screen.getByRole("button", { name: "Salvar vínculo" }));
  await screen.findByText("Alteração salva.");
  await user.click(screen.getByRole("button", { name: "Remover vínculo" }));
  await user.click(screen.getByRole("button", { name: "Confirmar" }));
  expect(writes().map(([, req]) => req.method)).toEqual(["PUT", "DELETE"]);
  for (const [url, req] of writes()) {
    expect(url).toBe("/v1/identity/users/account/groups/staff");
    expect(req.headers["Idempotency-Key"]).toBeTruthy();
  }
  expect(writes()[0][1].body).toBe(JSON.stringify({ companyId: "company" }));
  expect(writes()[1][1].body).toBeUndefined();
});


it.each([
  ["Reenviar convite", "pending_auth", "usuarios", "INVITE_NOT_PENDING", "não está aguardando"],
  ["Arquivar grupo", "active", "grupos", "GROUP_ARCHIVED", "grupo está arquivado"],
  ["Excluir grupo", "active", "grupos", "GROUP_IN_USE", "grupo ainda tem permissões ou vínculos"],
])("%s informa a causa do conflito", async (label, status, tab, code, message) => {
  const { user } = setup({ status, tab, write: () => reply(409, { code }) });
  await user.click(await screen.findByRole("button", { name: label }));
  await user.click(screen.getByRole("button", { name: "Confirmar" }));
  expect(await screen.findByRole("alert")).toHaveTextContent(message);
});

it.each([
  ["EMAIL_TAKEN", "usuário com esse e-mail"],
  ["GROUP_ARCHIVED", "grupo está arquivado"],
])("criação informa o conflito %s sem exibir código", async (code, message) => {
  const { user } = setup({ write: () => reply(409, { code }) });
  await user.click(await screen.findByRole("button", { name: "Criar usuário" }));
  const dialog = within(screen.getByRole("dialog", { name: "Criar usuário" }));
  await user.type(dialog.getByLabelText("Nome"), "Pessoa Nova");
  await user.type(dialog.getByLabelText("E-mail"), "nova@example.test");
  await user.click(await dialog.findByRole("checkbox", { name: "Atendimento" }));
  await user.click(dialog.getByRole("button", { name: "Criar usuário" }));
  expect(await dialog.findByRole("alert")).toHaveTextContent(message);
  expect(dialog.queryByLabelText("Código de ativação")).toBeNull();
});

it("edita escopo financeiro por PUT e preserva a chave no retry", async () => {
  const { user, writes } = setup({ write: () => reply(403, { code: "FINANCE_SCOPE_ESCALATION" }) });
  await user.click(await screen.findByRole("button", { name: "Editar usuário" }));
  expect(await screen.findByRole("checkbox", { name: /Empresa A/ })).toBeChecked();
  await user.click(screen.getByRole("checkbox", { name: /Empresa B/ }));
  await user.click(screen.getByRole("radio", { name: /Acesso global/ }));
  expect(screen.queryByRole("checkbox", { name: /Empresa B/ })).toBeNull();
  await user.click(screen.getByRole("radio", { name: /Restrito a CNPJs/ }));
  expect(screen.getByRole("checkbox", { name: /Empresa B/ })).toBeChecked();
  const save = screen.getByRole("button", { name: "Salvar acesso financeiro" });
  await user.click(save);
  expect(await screen.findByRole("alert")).toHaveTextContent(/acesso financeiro mais amplo/);
  await user.click(save);
  expect(writes()).toHaveLength(2);
  const [url, req] = writes()[0];
  expect(url).toBe("/v1/identity/users/account/finance-scope");
  expect(req.method).toBe("PUT");
  expect(JSON.parse(req.body)).toEqual({ scope: "restricted", companyIds: ["company", "other"] });
  expect(req.headers["Idempotency-Key"]).toBeTruthy();
  expect(writes()[1][1].headers["Idempotency-Key"]).toBe(req.headers["Idempotency-Key"]);
});

it("restringe as opções do gestor restrito e inclui o CNPJ no POST de criação", async () => {
  const { user, writes } = setup({ actorScope: "restricted", write: () => reply(201, { bootstrapToken: "convite" }) });
  await user.click(await screen.findByRole("button", { name: "Criar usuário" }));
  const dialog = within(screen.getByRole("dialog"));
  await user.click(await dialog.findByRole("checkbox", { name: /Empresa A/ }));
  expect(dialog.queryByRole("checkbox", { name: /Empresa B/ })).toBeNull();
  expect(dialog.queryByRole("radio", { name: /Acesso global/ })).toBeNull();
  await user.type(dialog.getByLabelText("Nome"), "Pessoa Nova");
  await user.type(dialog.getByLabelText("E-mail"), "nova@example.test");
  await user.click(dialog.getByRole("checkbox", { name: "Atendimento" }));
  await user.click(dialog.getByRole("button", { name: "Criar usuário" }));
  expect(writes()).toHaveLength(1);
  expect(JSON.parse(writes()[0][1].body)).toMatchObject({ financeScope: "restricted", financeCompanyIds: ["company"] });
});

it("bloqueia cadastro se a consulta de empresas for negada", async () => {
  const { user, writes } = setup({ selectableStatus: 403 });
  await user.click(await screen.findByRole("button", { name: "Criar usuário" }));
  const dialog = within(screen.getByRole("dialog"));
  expect(await dialog.findByRole("alert")).toHaveTextContent(/Acesso negado/);
  expect(dialog.getByRole("button", { name: "Criar usuário" })).toBeDisabled();
  expect(writes()).toHaveLength(0);
});

it.each([
  ["global", { scope: "global", companyIds: [] }],
  ["restrito com CNPJ fora do alcance", { scope: "restricted", companyIds: ["company", "other"] }],
])("bloqueia a edição pelo gestor restrito quando o alvo é %s", async (_label, targetScope) => {
  const { user, writes } = setup({ actorScope: "restricted", targetScope });
  await user.click(await screen.findByRole("button", { name: "Editar usuário" }));
  const dialog = within(screen.getByRole("dialog"));
  expect(await dialog.findByRole("alert")).toHaveTextContent(/acesso financeiro mais amplo/);
  expect(dialog.queryByRole("button", { name: "Salvar acesso financeiro" })).toBeNull();
  expect(writes()).toHaveLength(0);
});

it("mostra a carga do seletor e bloqueia o cadastro até a resposta", async () => {
  const { promise, resolve } = Promise.withResolvers();
  const { user, writes } = setup({ selectableResponse: promise });
  await user.click(await screen.findByRole("button", { name: "Criar usuário" }));
  const dialog = within(screen.getByRole("dialog"));
  const fields = within(dialog.getByRole("group", { name: "Acesso financeiro por CNPJ" }));
  expect(await fields.findByRole("status")).toHaveTextContent(/Carregando/);
  expect(dialog.getByRole("button", { name: "Criar usuário" })).toBeDisabled();
  expect(writes()).toHaveLength(0);

  resolve(reply(200, { items: [{ id: "company", name: "Empresa A", document: "11" }] }));
  expect(await fields.findByRole("checkbox", { name: /Empresa A/ })).toBeVisible();
  expect(fields.queryByRole("status")).toBeNull();
  expect(dialog.getByRole("button", { name: "Criar usuário" })).toBeEnabled();
});

it("mostra a lista vazia e permite manter o escopo restrito sem CNPJs", async () => {
  const { user } = setup({ selectableResponse: reply(200, { items: [] }) });
  await user.click(await screen.findByRole("button", { name: "Criar usuário" }));
  const dialog = within(screen.getByRole("dialog"));
  const fields = within(dialog.getByRole("group", { name: "Acesso financeiro por CNPJ" }));
  expect(await fields.findByText("Nenhuma empresa disponível para seleção.")).toBeVisible();
  expect(fields.queryByRole("checkbox")).toBeNull();
  expect(fields.getByRole("radio", { name: /Restrito a CNPJs/ })).toBeChecked();
  expect(dialog.getByRole("button", { name: "Criar usuário" })).toBeEnabled();
});

it("bloqueia o salvamento do escopo quando a consulta de empresas retorna 503", async () => {
  const { user, writes } = setup({ selectableStatus: 503 });
  await user.click(await screen.findByRole("button", { name: "Editar usuário" }));
  const dialog = within(screen.getByRole("dialog"));
  const fields = within(await dialog.findByRole("group", { name: "Acesso financeiro por CNPJ" }));
  expect(await fields.findByRole("alert")).toBeVisible();
  expect(fields.getByRole("button", { name: "Atualizar" })).toBeEnabled();
  const save = dialog.getByRole("button", { name: "Salvar acesso financeiro" });
  expect(save).toBeDisabled();
  await user.click(save);
  expect(writes()).toHaveLength(0);
});
