import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";
import Configuracoes from "@/modules/configuracoes/index.jsx";
import { parseRoute } from "@/AuthenticatedApp.jsx";
import { resetQueryClientForTests } from "@/tenant/query.js";

const group = { id: "group", name: "Recepção", code: "recepcao", version: 3 };

beforeEach(resetQueryClientForTests);

function context(permissions, failure = 0) {
  const sessionUser = { id: "user", companyId: "company", effectivePermissions: permissions };
  const token = "x." + btoa(JSON.stringify({ tenant_id: "tenant", company_id: "company", sub: "user" })) + ".x";
  const fetchImpl = vi.fn(async (url, init) => {
    const status = url.endsWith("/permissions") ? failure : init.method === "PATCH" ? failure : 0;
    const payload = url.endsWith("/groups/group") ? group :
      url === "/v1/identity/groups" ? { items: [group] } : { items: [], version: 3 };
    return { ok: !status, status: status || 200, json: async () => payload };
  });
  return { fetchImpl, apiBase: "", session: { currentUser: () => sessionUser, getAccessToken: () => token } };
}

it("oculta o item sem concessão e bloqueia o deep link sem consultar dados", () => {
  const ctx = context(undefined);
  const page = render(<Configuracoes ctx={ctx} preferenceLoading />);
  expect(screen.queryByRole("link", { name: "Administração de acessos" })).toBeNull();
  ctx.fetchImpl.mockClear();
  const route = parseRoute("#/settings/access");
  expect(route).toEqual({ name: "settings", tab: "access" });
  page.rerender(<Configuracoes ctx={ctx} activeTab={route.tab} />);
  expect(screen.getByRole("alert")).toHaveTextContent("403");
  expect(ctx.fetchImpl).not.toHaveBeenCalled();
});

it("exibe o item para leitura e omite formulários e consultas sem concessão", async () => {
  const ctx = context(["identity.group:read"]);
  const page = render(<Configuracoes ctx={ctx} preferenceLoading />);
  expect(screen.getByRole("link", { name: "Administração de acessos" })).toHaveAttribute("href", "#/settings/access");
  page.rerender(<Configuracoes ctx={ctx} activeTab="access" />);
  const user = userEvent.setup();
  await user.selectOptions(await screen.findByLabelText("Grupo"), group.id);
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
  render(<Configuracoes ctx={ctx} activeTab="access" />);
  await userEvent.setup().selectOptions(await screen.findByLabelText("Grupo"), group.id);
  expect(await screen.findByRole("alert")).toHaveTextContent("403");
  expect(screen.queryByRole("button", { name: "Salvar permissões" })).toBeNull();
});

it("envia a versão e chave de idempotência e bloqueia novo envio após 409", async () => {
  const ctx = context(["identity.group:read", "identity.group:write"], 409);
  render(<Configuracoes ctx={ctx} activeTab="access" />);
  const user = userEvent.setup();
  await user.selectOptions(await screen.findByLabelText("Grupo"), group.id);
  await user.click(await screen.findByRole("button", { name: "Salvar nome" }));
  await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("409"));
  const [, request] = ctx.fetchImpl.mock.calls.find(([, init]) => init.method === "PATCH");
  expect(JSON.parse(request.body)).toEqual({ name: group.name, version: 3 });
  expect(request.headers["Idempotency-Key"]).toBeTruthy();
  expect(screen.getByRole("button", { name: "Salvar nome" })).toBeDisabled();
});

it("consulta permissões e vínculos sem apresentar escrita quando só há leitura", async () => {
  const ctx = context(["identity.group:read", "identity.group_permission:read", "identity.user_group:read"]);
  render(<Configuracoes ctx={ctx} activeTab="access" />);
  const user = userEvent.setup();
  await user.selectOptions(await screen.findByLabelText("Grupo"), group.id);
  expect(await screen.findByText("Nenhuma permissão cadastrada.")).toBeVisible();
  expect(screen.queryByRole("button", { name: "Salvar permissões" })).toBeNull();
  const userId = "01234567-0123-4567-89ab-0123456789ab";
  await user.type(screen.getByLabelText("ID do usuário"), userId);
  await user.click(screen.getByRole("button", { name: "Consultar vínculos" }));
  expect(await screen.findByText("Nenhum vínculo cadastrado.")).toBeVisible();
  expect(screen.queryByRole("button", { name: "Salvar vínculo" })).toBeNull();
  expect(ctx.fetchImpl.mock.calls.some(([path]) => path === "/v1/identity/users/" + userId + "/groups")).toBe(true);
  expect(ctx.fetchImpl.mock.calls.some(([path]) => path.startsWith("/v1/identity/users?"))).toBe(false);
});

it("mostra 401 e oculta dados quando a API rejeita a sessão", async () => {
  const ctx = context(["identity.group:read"]);
  ctx.fetchImpl.mockResolvedValue({ ok: false, status: 401 });
  render(<Configuracoes ctx={ctx} activeTab="access" />);
  expect(await screen.findByRole("alert")).toHaveTextContent("401");
  expect(screen.queryByLabelText("Grupo")).toBeNull();
});
