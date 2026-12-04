import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";
import AccessAdmin from "@/modules/configuracoes/AccessAdmin.jsx";
import Configuracoes from "@/modules/configuracoes/index.jsx";
import { AuthenticatedApp, parseRoute } from "@/AuthenticatedApp.jsx";
import { resetQueryClientForTests } from "@/tenant/query.js";

const group = { id: "group", name: "Recepção", code: "recepcao", version: 3 };

beforeEach(resetQueryClientForTests);

function context(permissions, failure = 0, roles = []) {
  const sessionUser = { id: "user", companyId: "company", effectivePermissions: permissions, roles };
  const token = "x." + btoa(JSON.stringify({ tenant_id: "tenant", company_id: "company", sub: "user" })) + ".x";
  const fetchImpl = vi.fn(async (url, init) => {
    const status = url.endsWith("/permissions") ? failure : init.method === "PATCH" ? failure : 0;
    const payload = url.endsWith("/groups/group") ? group :
      url === "/v1/identity/groups" ? { items: [group] } : { items: [], version: 3 };
    return { ok: !status, status: status || 200, json: async () => payload };
  });
  return { fetchImpl, apiBase: "", session: { currentUser: () => sessionUser, getAccessToken: () => token } };
}

it("abre a criação de departamento pelo teclado e mantém o contrato de grupos", async () => {
  const ctx = context(["identity.group:read", "identity.group:write"]);
  render(<AccessAdmin ctx={ctx} activeTab="grupos" />);
  const user = userEvent.setup();
  const trigger = screen.getByRole("button", { name: "Novo departamento" });
  trigger.focus();
  await user.keyboard("{Enter}");
  expect(await screen.findByRole("dialog", { name: "Novo departamento" })).toBeVisible();
  await user.type(screen.getByLabelText("Código"), " compras ");
  await user.type(screen.getByLabelText("Nome"), " Compras ");
  await user.click(screen.getByRole("button", { name: "Criar departamento" }));
  await waitFor(() => {
    const [url, request] = ctx.fetchImpl.mock.calls.find(([, init]) => init.method === "POST") ?? [];
    expect(url).toBe("/v1/identity/groups");
    expect(JSON.parse(request.body)).toEqual({ code: "compras", name: "Compras" });
  });
  await user.keyboard("{Escape}");
  await waitFor(() => expect(trigger).toHaveFocus());
});

it("exibe Departamentos na navegação e no catálogo de menus", () => {
  render(<AccessAdmin ctx={context(["identity.group:read"])} activeTab="menus" />);
  expect(screen.getByRole("link", { name: "Departamentos" })).toHaveAttribute("href", "#/cadastros/grupos");
  expect(screen.getAllByText("Departamentos")).toHaveLength(2);
  expect(screen.queryByText("Grupos")).toBeNull();
});

it("convida na empresa ativa pelo teclado e trata falha e sucesso", async () => {
  const ctx = context(["identity.group:read", "identity.user:read", "identity:write"]);
  const fetch = ctx.fetchImpl.getMockImplementation();
  let finishInvite;
  ctx.fetchImpl.mockImplementation((url, init) => url === "/v1/auth/invite"
    ? new Promise((resolve) => { finishInvite = resolve; })
    : fetch(url, init));
  render(<AccessAdmin ctx={ctx} activeTab="usuarios" />);
  const user = userEvent.setup();
  const trigger = screen.getByRole("button", { name: "Novo usuário" });
  trigger.focus();
  await user.keyboard("{Enter}");
  expect(screen.getByRole("dialog", { name: "Convidar usuário" })).toBeVisible();
  expect(screen.getByLabelText("Nome")).toHaveFocus();
  await user.keyboard("{Escape}");
  await waitFor(() => expect(trigger).toHaveFocus());
  await user.keyboard(" ");
  await user.type(screen.getByLabelText("Nome"), "Pessoa Exemplo");
  await user.type(screen.getByLabelText("E-mail"), "pessoa@example.test");
  await user.type(screen.getByLabelText("Código do papel"), "operator");
  const submit = screen.getByRole("button", { name: "Gerar convite" });
  await user.click(submit);
  expect(submit).toBeDisabled();
  expect(screen.getByText("Salvando…")).toHaveAttribute("role", "status");
  const [, init] = ctx.fetchImpl.mock.calls.find(([url]) => url === "/v1/auth/invite");
  expect(init.method).toBe("POST");
  expect(init.headers["Idempotency-Key"]).toBeTruthy();
  expect(JSON.parse(init.body)).toEqual({
    name: "Pessoa Exemplo", email: "pessoa@example.test", roleCodes: ["operator"], companyIds: ["company"],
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
  expect(screen.queryByRole("button", { name: "Novo usuário" })).toBeNull();
});

it.each(["owner", "admin"])("omite o convite para %s sem identity:write", (role) => {
  const ctx = context(["identity.group:read", "identity.user:read"], 0, [role]);
  render(<AccessAdmin ctx={ctx} activeTab="usuarios" />);
  expect(screen.queryByRole("button", { name: "Novo usuário" })).toBeNull();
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
  expect(screen.getByRole("link", { name: "Administração de acessos" })).toHaveAttribute("href", "#/cadastros/grupos");
  page.rerender(<AccessAdmin ctx={ctx} activeTab="grupos" />);
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Detalhes de " + group.name }));
  await screen.findByRole("heading", { name: group.name });
  expect(screen.queryByRole("button", { name: "Novo departamento" })).toBeNull();
  expect(screen.queryByLabelText("Nome do departamento")).toBeNull();
  expect(screen.queryByRole("heading", { name: "Permissões do departamento" })).toBeNull();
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
  await user.click(await screen.findByRole("button", { name: "Detalhes de " + group.name }));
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


it("navega para Menus e resolve as três rotas de Cadastros", async () => {
  const ctx = context(["identity.group:read"]);
  const page = render(<AccessAdmin ctx={ctx} activeTab="grupos" />);
  const menus = screen.getByRole("link", { name: "Menus" });
  expect(menus).toHaveAttribute("href", "#/cadastros/menus");
  await userEvent.setup().click(menus);
  expect(location.hash).toBe("#/cadastros/menus");
  const route = parseRoute(location.hash);
  expect(route).toEqual({ name: "module", moduleId: "access_control", tab: "menus" });
  page.rerender(<AccessAdmin ctx={ctx} activeTab={route.tab} />);
  expect(screen.getByRole("heading", { name: "Menus" })).toBeVisible();
  expect(screen.getByText(/somente para consulta/)).toBeVisible();
  expect(screen.getAllByText("#/cadastros/grupos")).toHaveLength(2);
  expect(screen.getByText("#/m/cadastros")).toBeVisible();
  expect(parseRoute("#/cadastros/usuarios").tab).toBe("usuarios");
  expect(parseRoute("#/cadastros/grupos").tab).toBe("grupos");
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
      expect(await screen.findByRole("heading", { name: "Departamentos" })).toBeVisible();
      expect(location.hash).toBe("#/cadastros/grupos");
    }
  },
);

it.each([false, true])("substitui o alias pelo endereço canônico (autorizado=%s)", async (groupRead) => {
  history.replaceState(null, "", "#/settings/access");
  const ctx = shellContext(true, groupRead);
  render(<AuthenticatedApp ctx={ctx} />);
  if (groupRead) {
    expect(await screen.findByRole("heading", { name: "Departamentos" })).toBeVisible();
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
