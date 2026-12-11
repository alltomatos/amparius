import { beforeEach, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor, within } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";
import AccessAdmin from "@/modules/configuracoes/AccessAdmin.jsx";
import Configuracoes from "@/modules/configuracoes/index.jsx";
import { AuthenticatedApp, parseRoute } from "@/AuthenticatedApp.jsx";
import { Language } from "@/i18n.js";
import { resetQueryClientForTests } from "@/tenant/query.js";

const group = { id: "group", name: "Recepção", code: "recepcao", version: 3 };

beforeEach(resetQueryClientForTests);

function context(permissions, failure = 0, roles = []) {
  const sessionUser = { id: "user", companyId: "company", effectivePermissions: permissions, roles };
  const token = "x." + btoa(JSON.stringify({ tenant_id: "tenant", company_id: "company", sub: "user" })) + ".x";
  const fetchImpl = vi.fn(async (url, init) => {
    const status = url.endsWith("/permissions") ? failure : init.method === "PATCH" ? failure : 0;
    const payload = url.endsWith("/finance-scope") ? { scope: "global", companyIds: [] } :
      url.endsWith("/groups/group") ? group :
      url === "/v1/identity/groups" ? { items: [group] } : { items: [], version: 3 };
    return { ok: !status, status: status || 200, json: async () => payload };
  });
  return { fetchImpl, apiBase: "", session: { currentUser: () => sessionUser, getAccessToken: () => token } };
}

it("abre a criação de grupo pelo teclado e mantém o contrato de grupos", async () => {
  const ctx = context(["identity.group:read", "identity.group:write"]);
  render(<AccessAdmin ctx={ctx} activeTab="grupos" />);
  const user = userEvent.setup();
  const trigger = screen.getByRole("button", { name: "Criar grupo" });
  trigger.focus();
  await user.keyboard("{Enter}");
  expect(await screen.findByRole("dialog", { name: "Criar grupo" })).toBeVisible();
  await user.type(screen.getByLabelText("Código"), " compras ");
  await user.type(screen.getByLabelText("Nome"), " Compras ");
  await user.click(screen.getByRole("button", { name: "Salvar grupo" }));
  await waitFor(() => {
    const [url, request] = ctx.fetchImpl.mock.calls.find(([, init]) => init.method === "POST") ?? [];
    expect(url).toBe("/v1/identity/groups");
    expect(JSON.parse(request.body)).toEqual({ code: "compras", name: "Compras" });
  });
  await user.keyboard("{Escape}");
  await waitFor(() => expect(trigger).toHaveFocus());
});

it("convida na empresa ativa pelo teclado e trata falha e sucesso", async () => {
  const ctx = context(["identity.group:read", "identity.user:read", "identity.user:write"]);
  const fetch = ctx.fetchImpl.getMockImplementation();
  let finishInvite;
  ctx.fetchImpl.mockImplementation((url, init) => url === "/v1/identity/users"
    ? new Promise((resolve) => { finishInvite = resolve; })
    : fetch(url, init));
  render(<AccessAdmin ctx={ctx} activeTab="usuarios" />);
  const user = userEvent.setup();
  const trigger = screen.getByRole("button", { name: "Criar usuário" });
  trigger.focus();
  await user.keyboard("{Enter}");
  expect(screen.getByRole("dialog", { name: "Criar usuário" })).toBeVisible();
  expect(screen.getByLabelText("Nome")).toHaveFocus();
  await user.keyboard("{Escape}");
  await waitFor(() => expect(trigger).toHaveFocus());
  await user.keyboard(" ");
  await user.type(screen.getByLabelText("Nome"), "Pessoa Exemplo");
  await user.type(screen.getByLabelText("E-mail"), "pessoa@example.test");
  await user.click(await screen.findByRole("checkbox", { name: "Recepção" }));
  const submit = within(screen.getByRole("dialog")).getByRole("button", { name: "Criar usuário" });
  await user.click(submit);
  expect(submit).toBeDisabled();
  expect(screen.getByText("Salvando…")).toHaveAttribute("role", "status");
  const [, init] = ctx.fetchImpl.mock.calls.find(([url]) => url === "/v1/identity/users");
  expect(init.method).toBe("POST");
  expect(init.headers["Idempotency-Key"]).toBeTruthy();
  expect(JSON.parse(init.body)).toEqual({
    name: "Pessoa Exemplo", email: "pessoa@example.test", financeScope: "restricted", financeCompanyIds: [], groups: [{ groupId: "group", companyId: "company" }],
  });
  finishInvite({ ok: false, status: 403 });
  expect(await screen.findByRole("alert")).toHaveTextContent("Acesso negado");
  expect(submit).toBeEnabled();
  await user.click(submit);
  finishInvite({ ok: true, json: async () => ({ bootstrapToken: "codigo-ficticio" }) });
  expect(await screen.findByLabelText("Código de ativação")).toHaveValue("codigo-ficticio");
  await waitFor(() => expect(screen.getByLabelText("Código de ativação")).toHaveFocus());
});

it("omite o convite para quem só pode consultar usuários", () => {
  render(<AccessAdmin ctx={context(["identity.group:read", "identity.user:read"])} activeTab="usuarios" />);
  expect(screen.queryByRole("button", { name: "Criar usuário" })).toBeNull();
});

it.each(["owner", "admin"])("omite o convite para %s sem identity.user:write", (role) => {
  const ctx = context(["identity.group:read", "identity.user:read"], 0, [role]);
  render(<AccessAdmin ctx={ctx} activeTab="usuarios" />);
  expect(screen.queryByRole("button", { name: "Criar usuário" })).toBeNull();
});

it("oculta o item sem concessão e bloqueia o deep link sem consultar dados", () => {
  const ctx = context(undefined);
  const page = render(<Configuracoes ctx={ctx} preferenceLoading />);
  expect(screen.queryByRole("link", { name: "Administração de acessos" })).toBeNull();
  ctx.fetchImpl.mockClear();
  const route = parseRoute("#/settings/access");
  expect(route).toEqual({ name: "module", moduleId: "access_control", tab: "grupos" });
  page.rerender(<AccessAdmin ctx={ctx} activeTab={route.tab} />);
  expect(screen.getByRole("alert")).toHaveTextContent("403");
  expect(ctx.fetchImpl).not.toHaveBeenCalled();
});

it("exibe o item para leitura e omite formulários e consultas sem concessão", async () => {
  const ctx = context(["identity.group:read"]);
  const page = render(<Configuracoes ctx={ctx} preferenceLoading />);
  expect(screen.getByRole("link", { name: "Administração de acessos" })).toHaveAttribute("href", "#/cadastros");
  page.rerender(<AccessAdmin ctx={ctx} activeTab="grupos" />);
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Detalhes de " + group.name }));
  await screen.findByRole("heading", { name: group.name });
  expect(screen.queryByRole("button", { name: "Criar grupo" })).toBeNull();
  expect(screen.queryByLabelText("Nome do grupo")).toBeNull();
  expect(screen.queryByRole("heading", { name: "Permissões do grupo" })).toBeNull();
  expect(screen.queryByRole("heading", { name: "Vínculos de usuários" })).toBeNull();
  expect(ctx.fetchImpl.mock.calls.filter(([url]) => url.startsWith("/v1/identity")).map(([url]) => url))
    .toEqual(["/v1/identity/groups", "/v1/identity/groups/group"]);
});

it("mostra 403 ao consultar permissões e não monta o editor", async () => {
  const ctx = context(["identity.group:read", "identity.group_permission:read", "identity.group_permission:write"], 403);
  render(<AccessAdmin ctx={ctx} activeTab="grupos" />);
  await userEvent.setup().click(await screen.findByRole("button", { name: "Detalhes de " + group.name }));
  expect(await screen.findByRole("alert")).toHaveTextContent("403");
  expect(screen.queryByRole("button", { name: "Salvar permissões" })).toBeNull();
});

it("envia a versão e chave de idempotência e bloqueia novo envio após 409", async () => {
  const ctx = context(["identity.group:read", "identity.group:write"], 409);
  render(<AccessAdmin ctx={ctx} activeTab="grupos" />);
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Editar grupo " + group.name }));
  await user.click(await screen.findByRole("button", { name: "Salvar nome" }));
  await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("409"));
  const [, request] = ctx.fetchImpl.mock.calls.find(([, init]) => init.method === "PATCH");
  expect(JSON.parse(request.body)).toEqual({ name: group.name, version: 3 });
  expect(request.headers["Idempotency-Key"]).toBeTruthy();
  expect(screen.getByRole("button", { name: "Salvar nome" })).toBeDisabled();
});

it("consulta permissões e vínculos sem apresentar escrita quando só há leitura", async () => {
  const ctx = context(["identity.group:read", "identity.group_permission:read", "identity.user_group:read"]);
  render(<AccessAdmin ctx={ctx} activeTab="grupos" />);
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Detalhes de " + group.name }));
  expect(await screen.findByText("Nenhuma permissão cadastrada.")).toBeVisible();
  expect(screen.queryByRole("button", { name: "Salvar permissões" })).toBeNull();
  await user.keyboard("{Escape}");
  render(<AccessAdmin ctx={ctx} activeTab="usuarios" />);
  expect(screen.getByText(/exige permissão de leitura de usuários/)).toBeVisible();
  expect(screen.queryByLabelText("ID do usuário")).toBeNull();
  expect(ctx.fetchImpl.mock.calls.some(([path]) => path.startsWith("/v1/identity/users?"))).toBe(false);
});

it("mostra 401 e oculta dados quando a API rejeita a sessão", async () => {
  const ctx = context(["identity.group:read"]);
  ctx.fetchImpl.mockResolvedValue({ ok: false, status: 401 });
  render(<AccessAdmin ctx={ctx} activeTab="grupos" />);
  expect(await screen.findByRole("alert")).toHaveTextContent("401");
  expect(screen.queryByRole("button", { name: /^Detalhes de/ })).toBeNull();
});

it("não expõe o código de alcance legado nem converte a matriz para todos os registros", async () => {
  const ctx = context(["identity.group:read", "identity.group_permission:read", "identity.group_permission:write"]);
  const fetchGroup = ctx.fetchImpl.getMockImplementation();
  ctx.fetchImpl.mockImplementation((url, init) => url.endsWith("/permissions")
    ? Promise.resolve({ ok: true, json: async () => ({
      version: 3,
      items: [{ id: "legacy", moduleCode: "finance", action: "read", recordScope: "own" }],
    }) })
    : fetchGroup(url, init));
  render(<AccessAdmin ctx={ctx} activeTab="grupos" />);
  await userEvent.setup().click(await screen.findByRole("button", { name: "Detalhes de " + group.name }));
  expect(await screen.findByRole("alert")).toHaveTextContent("alcance incompatível");
  expect(screen.queryByText(/\bown\b/)).toBeNull();
  expect(screen.queryByRole("button", { name: "Salvar permissões" })).toBeNull();
});


it.each([["Grupos", "grupos"], ["Usuários", "usuarios"]])("abre %s pelo hub sem consultar dados antes da navegação", async (label, tab) => {
  const ctx = context(["identity.group:read", "identity.user:read"]);
  const page = render(<AccessAdmin ctx={ctx} activeTab={parseRoute("#/cadastros").tab} />);
  expect(screen.getByRole("heading", { name: "Cadastros" })).toHaveFocus();
  expect(screen.getAllByRole("link").map((link) => link.textContent)).toEqual(["Grupos", "Usuários"]);
  expect(ctx.fetchImpl).not.toHaveBeenCalled();
  const link = screen.getByRole("link", { name: label });
  link.focus();
  await userEvent.setup().keyboard("{Enter}");
  expect(location.hash).toBe("#/cadastros/" + tab);
  page.rerender(<AccessAdmin ctx={ctx} activeTab={parseRoute(location.hash).tab} />);
  expect(screen.getByRole("heading", { name: label })).toHaveFocus();
  expect(screen.getByRole("link", { name: "Cadastros" })).toHaveAttribute("href", "#/cadastros");
});

it("encaminha o endereço antigo de Menus para Grupos", () => {
  expect(parseRoute("#/cadastros/menus")).toEqual(parseRoute("#/cadastros/grupos"));
});

it("bloqueia a rota de usuários sem leitura de grupos e não consulta a API", () => {
  const ctx = context(["identity.user:read"]);
  render(<AccessAdmin ctx={ctx} activeTab="usuarios" />);
  expect(screen.getByRole("alert")).toHaveTextContent("403");
  expect(ctx.fetchImpl).not.toHaveBeenCalled();
});

it("mostra um estado vazio para usuários", async () => {
  const ctx = context(["identity.group:read", "identity.user:read"]);
  render(<AccessAdmin ctx={ctx} activeTab="usuarios" />);
  expect(await screen.findByText("Nenhum usuário cadastrado.")).toBeVisible();
});

function shellContext(catalog, groupRead) {
  const ctx = context(groupRead ? ["identity.group:read"] : []);
  const fetchIdentity = ctx.fetchImpl.getMockImplementation();
  ctx.fetchImpl.mockImplementation((url, init) => {
    if (url === "/v1/users/me/visible-modules") {
      return Promise.resolve({ ok: true, json: async () => ({ modules: catalog ? ["catalog"] : [] }) });
    }
    if (url === "/v1/users/me/ui-preference") {
      return Promise.resolve({ ok: true, json: async () => ({ navMode: "top", locale: "pt-BR" }) });
    }
    return fetchIdentity(url, init);
  });
  return ctx;
}

it.each([[false, false], [false, true], [true, false], [true, true]])(
  "mantém Catálogo e Cadastros independentes (catalog=%s, group:read=%s)",
  async (catalog, groupRead) => {
    history.replaceState(null, "", "#/home");
    const ctx = shellContext(catalog, groupRead);
    render(<AuthenticatedApp ctx={ctx} />);
    await screen.findByRole("heading", { name: "Módulos disponíveis" });
    await waitFor(() => expect(screen.getAllByRole("button", { name: "Configurações" })).toHaveLength(2));
    expect(screen.queryAllByRole("button", { name: "Catálogo" })).toHaveLength(catalog ? 2 : 0);
    expect(screen.queryAllByRole("button", { name: "Cadastros" })).toHaveLength(groupRead ? 2 : 0);
    if (groupRead) {
      await userEvent.setup().click(screen.getAllByRole("button", { name: "Cadastros" })[0]);
      expect(await screen.findByRole("heading", { name: "Cadastros" })).toBeVisible();
      expect(location.hash).toBe("#/cadastros");
    }
  },
);

it.each([false, true])("substitui o alias pelo endereço canônico (autorizado=%s)", async (groupRead) => {
  history.replaceState(null, "", "#/settings/access");
  const ctx = shellContext(true, groupRead);
  render(<AuthenticatedApp ctx={ctx} />);
  if (groupRead) {
    expect(await screen.findByRole("heading", { name: "Grupos" })).toBeVisible();
    expect(await screen.findByRole("button", { name: "Detalhes de " + group.name })).toBeVisible();
  } else {
    expect(await screen.findByRole("alert")).toHaveTextContent(/não está disponível/);
    expect(ctx.fetchImpl.mock.calls.some(([url]) => url.startsWith("/v1/identity"))).toBe(false);
  }
  expect(location.hash).toBe("#/cadastros/grupos");
});

it("restringe o filtro por departamento à página e omite usuários com vínculo não verificado", async () => {
  const ctx = context(["identity.group:read", "identity.user:read", "identity.user_group:read"]);
  const fetchIdentity = ctx.fetchImpl.getMockImplementation();
  const users = Array.from({ length: 13 }, (_, index) => ({
    id: "user-" + (index + 1), name: "Pessoa " + (index + 1), email: "teste" + index + "@example.test", status: "active",
  }));
  const result = (items) => ({ ok: true, json: async () => ({ items }) });
  ctx.fetchImpl.mockImplementation(async (url, init) => {
    if (url === "/v1/identity/users?limit=200") return result(users);
    if (url === "/v1/identity/users/user-1/groups") return { ok: false, status: 403 };
    if (url === "/v1/identity/users/user-13/groups") return result([{ groupId: group.id, groupName: group.name }]);
    if (url.startsWith("/v1/identity/users/")) return result([]);
    return fetchIdentity(url, init);
  });
  render(<AccessAdmin ctx={ctx} activeTab="usuarios" />);
  const user = userEvent.setup();
  const filter = await screen.findByLabelText("Departamento nesta página");
  expect(filter).toHaveAccessibleDescription(/até 12 por vez/);
  await user.selectOptions(filter, group.id);
  expect(await screen.findByText(/Alguns vínculos desta página/)).toBeVisible();
  expect(screen.queryByText("Pessoa 1")).toBeNull();
  expect(screen.queryByText("Pessoa 13")).toBeNull();
  expect(ctx.fetchImpl.mock.calls.some(([url]) => url.endsWith("/user-13/groups"))).toBe(false);
  await user.click(screen.getByRole("button", { name: "Próxima" }));
  expect(await screen.findByText("Pessoa 13")).toBeVisible();
  expect(screen.getByText("Página 2 de 2")).toBeVisible();
});

it.each([
  ["PASSWORD_POLICY", 400, "Informe uma senha com pelo menos 6 caracteres"],
  ["USER_PENDING_ACTIVATION", 409, "O usuário ainda aguarda ativação"],
])("redefine com versão e trata %s", async (code, status, message) => {
  const ctx = context(["identity.group:read", "identity.user:read", "identity.user:write"]);
  const originalFetch = ctx.fetchImpl.getMockImplementation();
  ctx.fetchImpl.mockImplementation(async (url, init) => {
    if (url.endsWith("/reset-password")) return { ok: false, status, json: async () => ({ code }) };
    if (url.includes("/users?")) return { ok: true, json: async () => ({
      items: [{ id: "account", name: "Pessoa Exemplo", status: "active", version: 7 }],
    }) };
    return originalFetch(url, init);
  });
  render(<AccessAdmin ctx={ctx} activeTab="usuarios" />);
  const user = userEvent.setup();
  const trigger = await screen.findByRole("button", { name: "Redefinir senha" });
  await user.click(trigger);
  const password = screen.getByLabelText("Nova senha");
  expect(password).toHaveFocus();
  await user.type(password, "teste123");
  await user.type(screen.getByLabelText("Confirmar nova senha"), "teste123");
  await user.click(screen.getByRole("button", { name: "Salvar nova senha" }));
  expect(await screen.findByRole("alert")).toHaveTextContent(message);
  const [, request] = ctx.fetchImpl.mock.calls.find(([url]) => url === "/v1/identity/users/account/reset-password");
  expect(request.method).toBe("POST");
  expect(request.headers["Idempotency-Key"]).toBeTruthy();
  expect(JSON.parse(request.body)).toEqual({ password: "teste123", version: 7 });
  await user.keyboard("{Escape}");
  await waitFor(() => expect(trigger).toHaveFocus());
});

async function openReset(user, respond) {
  const ctx = context(["identity.group:read", "identity.user:read", "identity.user:write"]);
  const originalFetch = ctx.fetchImpl.getMockImplementation();
  ctx.fetchImpl.mockImplementation(async (url, init) => {
    const custom = await respond?.(url, init);
    if (custom) return custom;
    if (url.includes("/users?")) return { ok: true, json: async () => ({
      items: [{ id: "account", name: "Pessoa Exemplo", status: "active", version: 7 }],
    }) };
    return originalFetch(url, init);
  });
  render(<AccessAdmin ctx={ctx} activeTab="usuarios" />);
  await user.click(await screen.findByRole("button", { name: "Redefinir senha" }));
  return ctx;
}

const resetCalls = (ctx) => ctx.fetchImpl.mock.calls.filter(([url, init]) =>
  url.endsWith("/reset-password") && init?.method === "POST");

it("bloqueia a redefinição com senhas diferentes, foca a confirmação e não chama a API", async () => {
  const user = userEvent.setup();
  const ctx = await openReset(user);
  const password = screen.getByLabelText("Nova senha");
  const confirmation = screen.getByLabelText("Confirmar nova senha");
  await user.type(password, "teste123");
  await user.type(confirmation, "teste124");
  await user.click(screen.getByRole("button", { name: "Salvar nova senha" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("As senhas não conferem. Digite a mesma senha nos dois campos.");
  expect(confirmation).toHaveFocus();
  expect(resetCalls(ctx)).toHaveLength(0);
  await user.clear(confirmation);
  expect(screen.queryByText(/As senhas não conferem/)).toBeNull();
  await user.type(confirmation, "teste123");
  await user.click(screen.getByRole("button", { name: "Salvar nova senha" }));
  await waitFor(() => expect(resetCalls(ctx)).toHaveLength(1));
  const [, request] = resetCalls(ctx)[0];
  expect(request.headers["Idempotency-Key"]).toBeTruthy();
  expect(JSON.parse(request.body)).toEqual({ password: "teste123", version: 7 });
});

it.each([
  ["menos de 6 caracteres", "abc12"],
  ["sem número", "abcdef"],
  ["sem letra", "123456"],
])("bloqueia a redefinição fora da D-PWD1 (%s) e foca a nova senha", async (_case, password) => {
  const user = userEvent.setup();
  const ctx = await openReset(user);
  const field = screen.getByLabelText("Nova senha");
  await user.type(field, password);
  await user.type(screen.getByLabelText("Confirmar nova senha"), password);
  await user.click(screen.getByRole("button", { name: "Salvar nova senha" }));
  expect(await screen.findByRole("alert"))
    .toHaveTextContent("Informe uma senha com pelo menos 6 caracteres, contendo letras e números");
  expect(field).toHaveFocus();
  expect(resetCalls(ctx)).toHaveLength(0);
});

it("envia uma única vez no duplo clique, limpa as senhas e restaura o foco no Escape", async () => {
  const user = userEvent.setup();
  let finish;
  const pending = new Promise((resolve) => { finish = resolve; });
  const ctx = await openReset(user);
  const originalFetch = ctx.fetchImpl.getMockImplementation();
  ctx.fetchImpl.mockImplementation((url, init) =>
    url.endsWith("/reset-password") && init?.method === "POST" ? pending : originalFetch(url, init));
  await user.type(screen.getByLabelText("Nova senha"), "teste123");
  await user.type(screen.getByLabelText("Confirmar nova senha"), "teste123");
  const submit = screen.getByRole("button", { name: "Salvar nova senha" });
  await user.click(submit);
  await user.click(submit);
  expect(screen.getByText("Salvando…")).toHaveAttribute("role", "status");
  expect(resetCalls(ctx)).toHaveLength(1);
  finish({ ok: true, json: async () => ({}) });
  expect(await screen.findByText("Alteração salva.")).toBeVisible();
  expect(screen.getByLabelText("Nova senha")).toHaveValue("");
  expect(screen.getByLabelText("Confirmar nova senha")).toHaveValue("");
  await user.keyboard("{Escape}");
  await waitFor(() => expect(screen.getByRole("button", { name: "Redefinir senha" })).toHaveFocus());
});

async function openDetail(user, detail, detailResponse) {
  const ctx = context(["identity.group:read", "identity.user:read", "identity.user_group:read"]);
  ctx.switcher = { listCompanies: () => [{ id: "company", legalName: "Original Ltda" }] };
  const originalFetch = ctx.fetchImpl.getMockImplementation();
  ctx.fetchImpl.mockImplementation(async (url, init) => {
    if (url === "/v1/identity/users?limit=200") return { ok: true, json: async () => ({ items: [
      { id: "account", name: "Pessoa Exemplo", email: "pessoa@example.test", status: "active", version: 7 },
    ] }) };
    if (url === "/v1/identity/users/account") {
      return detailResponse ?? { ok: true, json: async () => detail };
    }
    return originalFetch(url, init);
  });
  render(<AccessAdmin ctx={ctx} activeTab="usuarios" />);
  await user.click(await screen.findByRole("button", { name: "Ver detalhes de Pessoa Exemplo" }));
  return ctx;
}

const detailBase = { id: "account", name: "Pessoa Exemplo", email: "pessoa@example.test", status: "active", version: 7, permissionVersion: 4 };

it("abre o detalhe com nome, grupos, empresa do vínculo e vínculo global", async () => {
  const user = userEvent.setup();
  await openDetail(user, { ...detailBase, groups: [
    { groupId: "g1", groupCode: "recepcao", groupName: "Recepção", companyId: "company" },
    { groupId: "g2", groupCode: "ti", groupName: "TI", companyId: null },
    { groupId: "g3", groupCode: "adm", groupName: "Administração", companyId: "outra" },
  ] });
  const dialogElement = await screen.findByRole("dialog", { name: "Detalhes de Pessoa Exemplo" });
  const dialog = within(dialogElement);
  expect(await dialog.findByText("pessoa@example.test")).toBeVisible();
  expect(dialog.getByText("Ativo")).toBeVisible();
  expect(dialog.getByText("Recepção")).toBeVisible();
  expect(dialog.getByText(/Original Ltda/)).toBeVisible();
  expect(dialog.getByText(/Todas as empresas/)).toBeVisible();
  expect(dialog.getByText(/Outra empresa/)).toBeVisible();
  expect(dialogElement.contains(document.activeElement)).toBe(true);
  await user.keyboard("{Escape}");
  await waitFor(() => expect(screen.getByRole("button", { name: "Ver detalhes de Pessoa Exemplo" })).toHaveFocus());
});

it("mostra carregamento e o estado vazio de grupos", async () => {
  let finish;
  const pending = new Promise((resolve) => { finish = resolve; });
  const user = userEvent.setup();
  await openDetail(user, null, pending);
  expect(within(screen.getByRole("dialog")).getByText("Carregando detalhes…")).toHaveAttribute("role", "status");
  finish({ ok: true, json: async () => ({ ...detailBase, groups: [] }) });
  expect(await screen.findByText("Sem grupos vinculados.")).toBeVisible();
  expect(screen.queryByRole("alert")).toBeNull();
});

it("trata 404 USER_NOT_FOUND e recarrega a lista", async () => {
  const user = userEvent.setup();
  const ctx = await openDetail(user, null, { ok: false, status: 404, json: async () => ({ code: "USER_NOT_FOUND" }) });
  expect(await screen.findByRole("alert")).toHaveTextContent("Usuário não encontrado. A lista pode estar desatualizada");
  const listCalls = () => ctx.fetchImpl.mock.calls.filter(([url]) => url === "/v1/identity/users?limit=200").length;
  expect(listCalls()).toBe(1);
  await user.click(screen.getByRole("button", { name: "Recarregar a lista" }));
  await waitFor(() => expect(listCalls()).toBe(2));
});

it("distingue 403 e oferece nova tentativa sem recarregar a lista", async () => {
  const user = userEvent.setup();
  await openDetail(user, null, { ok: false, status: 403, json: async () => ({ code: "PERMISSION_DENIED" }) });
  expect(await screen.findByRole("alert")).toHaveTextContent("Acesso negado");
  expect(screen.queryByRole("button", { name: "Recarregar a lista" })).toBeNull();
  expect(screen.getByRole("button", { name: "Tentar novamente" })).toBeVisible();
});

it("traduz status e o fechar do modal no es-419", async () => {
  const ctx = context(["identity.group:read", "identity.user:read", "identity.user_group:read"]);
  const originalFetch = ctx.fetchImpl.getMockImplementation();
  const people = [
    { id: "u-active", name: "Ana Activa", email: "ana@example.test", status: "active", version: 2 },
    { id: "u-pending", name: "Pablo Pendiente", email: "pablo@example.test", status: "pending_auth", version: 1 },
    { id: "u-inactive", name: "Inés Inactiva", email: "ines@example.test", status: "inactive", version: 3 },
  ];
  ctx.fetchImpl.mockImplementation(async (url, init) => {
    if (url === "/v1/identity/users?limit=200") return { ok: true, json: async () => ({ items: people }) };
    if (url === "/v1/identity/users/u-active") return { ok: true, json: async () => ({ ...people[0], groups: [] }) };
    return originalFetch(url, init);
  });
  render(<Language.Provider value={{ locale: "es-419", messages: {} }}>
    <AccessAdmin ctx={ctx} activeTab="usuarios" />
  </Language.Provider>);
  const user = userEvent.setup();
  expect((await screen.findAllByText("Activo")).length).toBeGreaterThan(0);
  expect(screen.getAllByText("Pendiente de activación").length).toBeGreaterThan(0);
  expect(screen.getAllByText("Inactivo").length).toBeGreaterThan(0);
  expect(screen.queryByText("Ativo")).toBeNull();
  expect(screen.queryByText("Aguardando ativação")).toBeNull();
  await user.click(screen.getByRole("button", { name: "Ver detalles de Ana Activa" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Detalles de Ana Activa" }));
  expect(await dialog.findByText("Activo")).toBeVisible();
  expect(dialog.getByRole("button", { name: "Cerrar" })).toBeVisible();
  expect(dialog.queryByRole("button", { name: "Fechar" })).toBeNull();
});

it("revalida ao reabrir, mantém o cache na tela e aplica a resposta nova", async () => {
  const ctx = context(["identity.group:read", "identity.user:read", "identity.user_group:read"]);
  const originalFetch = ctx.fetchImpl.getMockImplementation();
  const person = { id: "account", name: "Pessoa Exemplo", email: "pessoa@example.test", status: "active", version: 7 };
  let detailCalls = 0;
  let release;
  const pending = new Promise((resolve) => { release = resolve; });
  ctx.fetchImpl.mockImplementation(async (url, init) => {
    if (url === "/v1/identity/users?limit=200") return { ok: true, json: async () => ({ items: [person] }) };
    if (url === "/v1/identity/users/account") {
      detailCalls += 1;
      if (detailCalls === 1) return { ok: true, json: async () => ({ ...person, groups: [] }) };
      return pending;
    }
    return originalFetch(url, init);
  });
  render(<AccessAdmin ctx={ctx} activeTab="usuarios" />);
  const user = userEvent.setup();
  const trigger = await screen.findByRole("button", { name: "Ver detalhes de Pessoa Exemplo" });
  await user.click(trigger);
  expect(await within(await screen.findByRole("dialog")).findByText("pessoa@example.test")).toBeVisible();
  await user.keyboard("{Escape}");
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(trigger).toHaveFocus();
  await user.click(trigger);
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByText("Pessoa Exemplo")).toBeVisible();
  expect(dialog.queryByText("Carregando detalhes…")).toBeNull();
  await waitFor(() => expect(detailCalls).toBe(2));
  release({ ok: true, json: async () => ({ ...person, name: "Pessoa Atualizada", groups: [] }) });
  expect(await dialog.findByText("Pessoa Atualizada")).toBeVisible();
  expect(dialog.queryByText("Pessoa Exemplo")).toBeNull();
});

it("bloqueia a criação sem grupo, avisa e foca o primeiro grupo", async () => {
  const ctx = context(["identity.group:read", "identity.user:read", "identity.user:write"]);
  render(<AccessAdmin ctx={ctx} activeTab="usuarios" />);
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Criar usuário" }));
  const dialog = within(screen.getByRole("dialog", { name: "Criar usuário" }));
  await user.type(dialog.getByLabelText("Nome"), "Pessoa Sem Grupo");
  await user.type(dialog.getByLabelText("E-mail"), "semgrupo@example.test");
  await user.click(dialog.getByRole("button", { name: "Criar usuário" }));
  expect(await dialog.findByRole("alert"))
    .toHaveTextContent("Sem grupo, o usuário não conseguirá ativar o acesso. Selecione ao menos um grupo.");
  expect(dialog.getByRole("checkbox", { name: "Recepção" })).toHaveFocus();
  expect(ctx.fetchImpl.mock.calls.some(([url, init]) => url === "/v1/identity/users" && init?.method === "POST")).toBe(false);
  await user.click(dialog.getByRole("checkbox", { name: "Recepção" }));
  expect(dialog.queryByRole("alert")).toBeNull();
  await user.click(dialog.getByRole("button", { name: "Criar usuário" }));
  await waitFor(() => {
    const post = ctx.fetchImpl.mock.calls.find(([url, init]) => url === "/v1/identity/users" && init?.method === "POST");
    expect(JSON.parse(post[1].body).groups).toEqual([{ groupId: "group", companyId: "company" }]);
  });
});

it("avisa no detalhe quando o usuário pendente não tem grupo", async () => {
  const user = userEvent.setup();
  await openDetail(user, { ...detailBase, status: "pending_auth", groups: [] });
  const dialog = within(await screen.findByRole("dialog", { name: "Detalhes de Pessoa Exemplo" }));
  expect(await dialog.findByRole("alert"))
    .toHaveTextContent("Usuário aguardando ativação sem grupo. A ativação falhará até vincular um grupo com empresa e permissão.");
});

it("traduz Cadastros e Usuários no es-419 sem texto fixo em pt-BR", async () => {
  const ctx = context(["identity.group:read", "identity.group:write", "identity.user:read",
    "identity.user:write", "identity.user_group:read"]);
  render(<Language.Provider value={{ locale: "es-419", messages: {} }}>
    <AccessAdmin ctx={ctx} activeTab="usuarios" />
  </Language.Provider>);
  expect(await screen.findByRole("heading", { name: "Usuarios" })).toBeVisible();
  expect(await screen.findByText("Buscar usuarios")).toBeVisible();
  expect(screen.getByText("Estado")).toBeVisible();
  expect(screen.getByText("No hay usuarios registrados.")).toBeVisible();
  expect(screen.getByRole("button", { name: "Crear usuario" })).toBeVisible();
  expect(screen.queryByText("Usuários")).toBeNull();
  expect(screen.queryByText("Status")).toBeNull();
  expect(screen.queryByText("Nenhum usuário cadastrado.")).toBeNull();

  cleanup();
  render(<Language.Provider value={{ locale: "es-419", messages: {} }}>
    <AccessAdmin ctx={ctx} activeTab="grupos" />
  </Language.Provider>);
  expect(await screen.findByRole("heading", { name: "Grupos" })).toBeVisible();
  expect(screen.getByText("Buscar grupos")).toBeVisible();
  const user = userEvent.setup();
  await user.click(screen.getByRole("button", { name: "Crear grupo" }));
  const dialog = within(screen.getByRole("dialog", { name: "Crear grupo" }));
  expect(dialog.getByLabelText("Código")).toBeVisible();
  expect(dialog.getByLabelText("Nombre")).toBeVisible();
  expect(dialog.getByRole("button", { name: "Guardar grupo" })).toBeVisible();
  expect(screen.queryByText("Criar grupo")).toBeNull();
});

it("traduz o índice de Cadastros no es-419", async () => {
  const ctx = context(["identity.group:read", "identity.user:read"]);
  render(<Language.Provider value={{ locale: "es-419", messages: {} }}>
    <AccessAdmin ctx={ctx} />
  </Language.Provider>);
  expect(await screen.findByRole("heading", { name: "Datos maestros" })).toBeVisible();
  expect(screen.getByRole("link", { name: "Grupos" })).toBeVisible();
  expect(screen.getByRole("link", { name: "Usuarios" })).toBeVisible();
  expect(screen.queryByText("Cadastros")).toBeNull();
});

it("mostra 403 ao listar grupos e oferece atualizar", async () => {
  const ctx = context(["identity.group:read"]);
  ctx.fetchImpl.mockResolvedValue({ ok: false, status: 403 });
  render(<AccessAdmin ctx={ctx} activeTab="grupos" />);
  expect(await screen.findByRole("alert")).toHaveTextContent("403 — Acesso negado.");
  expect(screen.getByRole("button", { name: "Atualizar" })).toBeVisible();
});

it("mostra 409 e exige atualizar dados no conflito de criação", async () => {
  const ctx = context(["identity.group:read", "identity.user:read", "identity.user:write"]);
  const originalFetch = ctx.fetchImpl.getMockImplementation();
  ctx.fetchImpl.mockImplementation(async (url, init) => {
    if (url === "/v1/identity/users?limit=200") return { ok: true, json: async () => ({
      items: [{ id: "account", name: "Pessoa Exemplo", email: "pessoa@example.test", status: "active", version: 2 }],
    }) };
    if (url === "/v1/identity/users" && init?.method === "POST") {
      return { ok: false, status: 409, json: async () => ({}) };
    }
    return originalFetch(url, init);
  });
  render(<AccessAdmin ctx={ctx} activeTab="usuarios" />);
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Criar usuário" }));
  const dialog = within(screen.getByRole("dialog", { name: "Criar usuário" }));
  await user.type(dialog.getByLabelText("Nome"), "Pessoa Nova");
  await user.type(dialog.getByLabelText("E-mail"), "nova@example.test");
  await user.click(await dialog.findByRole("checkbox", { name: "Recepção" }));
  await user.click(dialog.getByRole("button", { name: "Criar usuário" }));
  expect(await dialog.findByRole("alert"))
    .toHaveTextContent("409 — Conflito. Atualize os dados antes de tentar novamente.");
  expect(dialog.getByRole("button", { name: "Atualizar dados" })).toBeVisible();
});

it("traduz o erro 403 no es-419", async () => {
  const ctx = context(["identity.group:read"]);
  ctx.fetchImpl.mockResolvedValue({ ok: false, status: 403 });
  render(<Language.Provider value={{ locale: "es-419", messages: {} }}>
    <AccessAdmin ctx={ctx} activeTab="grupos" />
  </Language.Provider>);
  expect(await screen.findByRole("alert")).toHaveTextContent("403 — Acceso denegado.");
  expect(screen.getByRole("button", { name: "Actualizar" })).toBeVisible();
});

it("traduz o detalhe de grupo no es-419", async () => {
  const ctx = context(["identity.group:read", "identity.group_permission:read"]);
  render(<Language.Provider value={{ locale: "es-419", messages: {} }}>
    <AccessAdmin ctx={ctx} activeTab="grupos" />
  </Language.Provider>);
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Detalles de Recepção" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Recepção" }));
  expect(await dialog.findByText("Código: recepcao · Versión: 3")).toBeVisible();
  expect(await dialog.findByText("Permisos del grupo")).toBeVisible();
  expect(await dialog.findByText("No hay permisos registrados.")).toBeVisible();
});

it("exige grupo com empresa e bloqueia vínculo só global", async () => {
  const ctx = context(["identity.group:read", "identity.user:read", "identity.user:write"]);
  render(<AccessAdmin ctx={ctx} activeTab="usuarios" />);
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Criar usuário" }));
  const dialog = within(screen.getByRole("dialog", { name: "Criar usuário" }));
  await user.type(dialog.getByLabelText("Nome"), "Pessoa Global");
  await user.type(dialog.getByLabelText("E-mail"), "global@example.test");
  await user.click(await dialog.findByRole("checkbox", { name: "Recepção" }));
  const company = dialog.getByLabelText("Empresa do vínculo");
  await user.selectOptions(company, "");
  await user.click(dialog.getByRole("button", { name: "Criar usuário" }));
  expect(await dialog.findByRole("alert"))
    .toHaveTextContent("Ao menos um grupo precisa ter empresa definida. 'Todo o tenant' não cria vínculo de empresa e a ativação falhará.");
  expect(company).toHaveFocus();
  expect(ctx.fetchImpl.mock.calls.some(([url, init]) => url === "/v1/identity/users" && init?.method === "POST")).toBe(false);

  await user.selectOptions(company, "company");
  await user.click(dialog.getByRole("button", { name: "Criar usuário" }));
  await waitFor(() => {
    const post = ctx.fetchImpl.mock.calls.find(([url, init]) => url === "/v1/identity/users" && init?.method === "POST");
    expect(JSON.parse(post[1].body).groups).toEqual([{ groupId: "group", companyId: "company" }]);
  });
});

it("permite grupo com empresa junto de um vínculo global", async () => {
  const ctx = context(["identity.group:read", "identity.user:read", "identity.user:write"]);
  const originalFetch = ctx.fetchImpl.getMockImplementation();
  const groups = [
    { id: "group", name: "Recepção", code: "recepcao", version: 3 },
    { id: "group-global", name: "TI", code: "ti", version: 1 },
  ];
  ctx.fetchImpl.mockImplementation(async (url, init) => {
    if (url === "/v1/identity/groups") return { ok: true, json: async () => ({ items: groups }) };
    return originalFetch(url, init);
  });
  render(<AccessAdmin ctx={ctx} activeTab="usuarios" />);
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Criar usuário" }));
  const dialog = within(screen.getByRole("dialog", { name: "Criar usuário" }));
  await user.type(dialog.getByLabelText("Nome"), "Pessoa Mista");
  await user.type(dialog.getByLabelText("E-mail"), "mista@example.test");
  await user.click(await dialog.findByRole("checkbox", { name: "Recepção" }));
  await user.click(await dialog.findByRole("checkbox", { name: "TI" }));
  const companies = dialog.getAllByLabelText("Empresa do vínculo");
  await user.selectOptions(companies[1], "");
  await user.click(dialog.getByRole("button", { name: "Criar usuário" }));
  await waitFor(() => {
    const post = ctx.fetchImpl.mock.calls.find(([url, init]) => url === "/v1/identity/users" && init?.method === "POST");
    expect(JSON.parse(post[1].body).groups).toEqual([
      { groupId: "group", companyId: "company" },
      { groupId: "group-global" },
    ]);
  });
});

it("avisa no detalhe o pendente só com vínculo global", async () => {
  const user = userEvent.setup();
  await openDetail(user, {
    ...detailBase, status: "pending_auth",
    groups: [{ groupId: "g1", groupCode: "recepcao", groupName: "Recepção", companyId: null }],
  });
  const dialog = within(await screen.findByRole("dialog", { name: "Detalhes de Pessoa Exemplo" }));
  expect(await dialog.findByRole("alert"))
    .toHaveTextContent("Usuário aguardando ativação sem vínculo de empresa. A ativação falhará até vincular um grupo com empresa e permissão e reenviar o convite.");
});
