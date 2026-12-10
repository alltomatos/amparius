// #260 FIN-UI-00: tela Configurações > Empresa.
// Cobre o estado restrito (matriz obrigatória), o aviso sem permissão de
// escrita, o cadastro com Idempotency-Key estável, a promoção da sessão sem
// novo login, a filial sob a matriz e as mensagens próprias de falha.
import { expect, it, vi } from "vitest";
import { act, render, screen, waitFor } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";
import CompanySettings from "@/modules/configuracoes/CompanySettings.jsx";

const FUTURE = "11222333000181";
const BRANCH = "11222333000262";
const OTHER_ROOT = "45723174000110";
const token = "test." + btoa(JSON.stringify({ tenant_id: "tenant", sub: "user" })) + ".test";
const reply = (status, payload) => new Response(payload ? JSON.stringify(payload) : null, { status });

function setup({
  hasCompany = false,
  permissions = ["read", "write"],
  companies = [],
  status = () => reply(200, { hasCompany }),
  write = () => reply(201, { companyId: "company", establishmentId: "est" }),
  promote,
  list = () => reply(200, { items: companies }),
} = {}) {
  const user = {
    id: "user",
    companyId: hasCompany ? "company" : null,
    restricted: !hasCompany,
    effectivePermissions: permissions.map((permission) => "identity.company:" + permission),
  };
  const onPromoted = vi.fn();
  const session = {
    getAccessToken: () => token,
    currentUser: () => user,
    expire: vi.fn(),
    refreshNow: vi.fn(async () => {
      if (promote) return promote(user);
      user.companyId = "company";
      user.restricted = false;
      return { user };
    }),
  };
  const fetchImpl = vi.fn((url, init = {}) => {
    if (url === "/v1/identity/company") return status();
    if (url.startsWith("/v1/companies")) return list(init.signal);
    if (init.method === "POST") return write(url, init);
    return reply(404, { code: "NOT_FOUND" });
  });
  const ctx = { fetchImpl, apiBase: "", session };
  const view = () => <CompanySettings ctx={ctx} onPromoted={onPromoted} />;
  const rendered = render(view());
  return {
    user,
    fetchImpl,
    update: () => rendered.rerender(view()),
    remount: () => { rendered.unmount(); return render(view()); },
    session,
    onPromoted,
    posts: () => fetchImpl.mock.calls.filter(([, init]) => init.method === "POST"),
  };
}

async function fillMatriz(user, { document = FUTURE, name = "Funerária Exemplo", kind = "funeral" } = {}) {
  await screen.findByText("Cadastro da matriz");
  await user.type(screen.getByLabelText("CNPJ da empresa"), document);
  await user.type(screen.getByLabelText("Nome da empresa"), name);
  await user.selectOptions(screen.getByLabelText("Tipo"), kind);
}

it("sessão restrita com identity.company:write mostra o bloqueio e o formulário da matriz", async () => {
  setup();
  expect(await screen.findByText("Cadastro da matriz")).toBeVisible();
  expect(screen.getByText(/Enquanto a empresa matriz não for cadastrada/)).toBeVisible();
  expect(screen.queryByText(/Peça a um administrador com permissão/)).toBeNull();
});

it("sessão restrita sem identity.company:write pede a um administrador e não mostra formulário", async () => {
  setup({ permissions: ["read"] });
  expect(await screen.findByText(/Peça a um administrador com permissão/)).toBeVisible();
  expect(screen.queryByText("Cadastro da matriz")).toBeNull();
});

it("sem identity.company:read a tela falha fechada", async () => {
  setup({ permissions: [] });
  expect(await screen.findByRole("alert")).toHaveTextContent("Você não tem permissão para ver os dados da empresa.");
});

it("CNPJ inválido é barrado no cliente, sem chamar o servidor", async () => {
  const { user, posts } = setup();
  const events = userEvent.setup();
  await fillMatriz(events, { document: "11222333000180" });
  await events.click(screen.getByRole("button", { name: "Cadastrar matriz" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("CNPJ inválido");
  const field = screen.getByLabelText("CNPJ da empresa");
  expect(field).toHaveFocus();
  expect(field).toHaveAttribute("aria-invalid", "true");
  expect(field).toHaveAccessibleDescription(expect.stringContaining("CNPJ inválido"));
  expect(posts()).toHaveLength(0);
});

it("cadastra a matriz, promove a sessão e libera a filial sem novo login", async () => {
  const { session, onPromoted, posts } = setup();
  const events = userEvent.setup();
  await fillMatriz(events);
  await events.type(screen.getByLabelText("CNPJ do estabelecimento matriz (opcional)"), FUTURE);
  await events.click(screen.getByRole("button", { name: "Cadastrar matriz" }));

  expect(await screen.findByText("Sessão atualizada: os módulos foram liberados.")).toBeVisible();
  expect(onPromoted).toHaveBeenCalledWith("company");
  expect(session.refreshNow).toHaveBeenCalledTimes(1);

  const [[url, init]] = posts();
  expect(posts()).toHaveLength(1);
  expect(url).toBe("/v1/identity/companies");
  const body = JSON.parse(init.body);
  expect(body).toMatchObject({
    document: FUTURE, name: "Funerária Exemplo", kind: "funeral",
    establishmentDocument: FUTURE,
  });
  expect(init.headers["Idempotency-Key"]).toBeTruthy();

  expect(await screen.findByText("Filiais")).toBeVisible();
  expect(screen.getByText("11.222.333/0001-81")).toBeVisible();
});

it("falha ao promover a sessão orienta sem perder o cadastro e não reenvia a matriz", async () => {
  const { session, posts } = setup({
    promote: async () => { throw Object.assign(new Error("offline"), { code: "OFFLINE", status: 0 }); },
  });
  const events = userEvent.setup();
  await fillMatriz(events);
  await events.click(screen.getByRole("button", { name: "Cadastrar matriz" }));

  expect(await screen.findByText(/A empresa foi cadastrada, mas não foi possível liberar os módulos/)).toBeVisible();
  expect(posts()).toHaveLength(1);
  expect(screen.getByText("11.222.333/0001-81")).toBeVisible();

  await events.click(screen.getByRole("button", { name: "Tentar atualizar a sessão" }));
  expect(session.refreshNow).toHaveBeenCalledTimes(2);
  expect(posts()).toHaveLength(1);
});

it("mantém a Idempotency-Key no retry do mesmo corpo", async () => {
  let attempts = 0;
  const { user, posts } = setup({
    write: () => (++attempts === 1 ? reply(500, { code: "INTERNAL_ERROR" }) : reply(201, { companyId: "company" })),
  });
  const events = userEvent.setup();
  await fillMatriz(events);
  const submit = screen.getByRole("button", { name: "Cadastrar matriz" });
  await events.click(submit);
  expect(await screen.findByRole("alert")).toHaveTextContent("Não foi possível concluir a operação");
  await events.click(submit);
  expect(await screen.findByText("Sessão atualizada: os módulos foram liberados.")).toBeVisible();
  const sent = posts();
  expect(sent).toHaveLength(2);
  expect(sent[0][1].headers["Idempotency-Key"]).toBe(sent[1][1].headers["Idempotency-Key"]);
});

it("403 PERMISSION_DENIED mostra mensagem própria", async () => {
  const { user } = setup({ write: () => reply(403, { code: "PERMISSION_DENIED" }) });
  const events = userEvent.setup();
  await fillMatriz(events);
  await events.click(screen.getByRole("button", { name: "Cadastrar matriz" }));
  expect(await screen.findByRole("alert"))
    .toHaveTextContent("Seu usuário não tem permissão para cadastrar empresa nesta conta.");
});

it("409 IDEMPOTENCY_CONFLICT mostra mensagem própria", async () => {
  const { user } = setup({ write: () => reply(409, { code: "IDEMPOTENCY_CONFLICT" }) });
  const events = userEvent.setup();
  await fillMatriz(events);
  await events.click(screen.getByRole("button", { name: "Cadastrar matriz" }));
  expect(await screen.findByRole("alert"))
    .toHaveTextContent("Esta tentativa já foi enviada com dados diferentes.");
});

it("409 TENANT_COMPANY_NOT_REGISTERED mantém a orientação de cadastrar a matriz", async () => {
  const { user } = setup({ write: () => reply(409, { code: "TENANT_COMPANY_NOT_REGISTERED" }) });
  const events = userEvent.setup();
  await fillMatriz(events);
  await events.click(screen.getByRole("button", { name: "Cadastrar matriz" }));
  expect(await screen.findByRole("alert"))
    .toHaveTextContent("A empresa ainda não foi cadastrada. Cadastre a matriz em Configurações > Empresa");
});

it("com empresa lista a matriz e cadastra filial com a mesma raiz", async () => {
  const { posts } = setup({
    hasCompany: true,
    companies: [{ id: "company", legalName: "Funerária Exemplo", cnpj: "**.***.***/0001-**", status: "active" }],
    write: () => reply(201, { establishmentId: "branch" }),
  });
  const events = userEvent.setup();
  expect(await screen.findByText("Funerária Exemplo")).toBeVisible();
  expect(screen.getByText("**.***.***/0001-**")).toBeVisible();
  expect(screen.getByText("Ativa")).toBeVisible();

  await events.type(screen.getByLabelText("CNPJ da filial"), BRANCH);
  await events.type(screen.getByLabelText("Nome da filial"), "Filial Centro");
  await events.click(screen.getByRole("button", { name: "Cadastrar filial" }));

  expect(await screen.findByText("Filial cadastrada.")).toBeVisible();
  const [[url, init]] = posts();
  expect(url).toBe("/v1/identity/companies/company/establishments");
  expect(JSON.parse(init.body)).toMatchObject({ document: BRANCH, name: "Filial Centro" });
});

it("409 COMPANY_DOCUMENT_NOT_SANITIZED na filial explica o saneamento", async () => {
  const { user } = setup({
    hasCompany: true,
    companies: [{ id: "company", legalName: "Funerária Exemplo", cnpj: "**.***.***/0001-**", status: "active" }],
    write: () => reply(409, { code: "COMPANY_DOCUMENT_NOT_SANITIZED" }),
  });
  const events = userEvent.setup();
  await screen.findByText("Filiais");
  await events.type(screen.getByLabelText("CNPJ da filial"), BRANCH);
  await events.type(screen.getByLabelText("Nome da filial"), "Filial Centro");
  await events.click(screen.getByRole("button", { name: "Cadastrar filial" }));
  expect(await screen.findByRole("alert"))
    .toHaveTextContent("O CNPJ da matriz é um dado legado que não pôde ser validado.");
});

it("depois de criar a matriz, filial com raiz diferente é barrada no cliente", async () => {
  const { user } = setup();
  const events = userEvent.setup();
  await fillMatriz(events);
  await events.click(screen.getByRole("button", { name: "Cadastrar matriz" }));
  await screen.findByText("Filiais");

  await events.type(screen.getByLabelText("CNPJ da filial"), OTHER_ROOT);
  await events.type(screen.getByLabelText("Nome da filial"), "Filial Outra Raiz");
  await events.click(screen.getByRole("button", { name: "Cadastrar filial" }));
  expect(await screen.findByRole("alert"))
    .toHaveTextContent("A raiz do CNPJ da filial deve ser igual à raiz da matriz.");
});

it("falha ao consultar a situação mostra o motivo e permite tentar de novo", async () => {
  let attempts = 0;
  setup({
    status: () => (++attempts === 1 ? reply(500, { code: "INTERNAL_ERROR" }) : reply(200, { hasCompany: false })),
  });
  expect(await screen.findByRole("alert")).toHaveTextContent("Não foi possível consultar a situação da empresa (HTTP_500)");
  expect(screen.queryByText("Cadastro da matriz")).toBeNull();
  await userEvent.setup().click(screen.getByRole("button", { name: "Tentar novamente" }));
  expect(await screen.findByText("Cadastro da matriz")).toBeVisible();
});

it("recupera sessão restrita com matriz salva após remontagem sem repetir POST", async () => {
  let saved = false;
  const app = setup({
    status: () => reply(200, { hasCompany: saved }),
    write: () => { saved = true; return reply(201, { companyId: "company" }); },
    promote: async (user) => ({ user }),
  });
  const events = userEvent.setup();
  await fillMatriz(events);
  await events.click(screen.getByRole("button", { name: "Cadastrar matriz" }));
  app.remount();
  await events.click(await screen.findByRole("button", { name: "Tentar atualizar a sessão" }));
  expect(await screen.findByRole("alert")).toHaveTextContent(/cadastro já está salvo/);
  expect(app.session.refreshNow).toHaveBeenCalledTimes(2);
  expect(app.posts()).toHaveLength(1);
});

it("rejeita consulta malformada sem oferecer cadastro", async () => {
  setup({ status: () => reply(200, { hasCompany: "false" }) });
  expect(await screen.findByRole("alert")).toHaveTextContent(/Não foi possível consultar a situação/);
  expect(screen.queryByText("Cadastro da matriz")).toBeNull();
});

it("descarta leitura atrasada e matriz criada em A antes de cadastrar filial em B", async () => {
  let saved = false;
  const requests = [];
  const app = setup({
    status: () => reply(200, { hasCompany: saved }),
    write: (url) => {
      if (url === "/v1/identity/companies") saved = true;
      return reply(201, { companyId: "company" });
    },
    list: (signal) => new Promise((resolve) => requests.push({ resolve, signal })),
  });
  const events = userEvent.setup();
  await fillMatriz(events);
  await events.click(screen.getByRole("button", { name: "Cadastrar matriz" }));
  await screen.findByText("Funerária Exemplo");
  await waitFor(() => expect(requests).toHaveLength(1));
  app.user.companyId = "B";
  app.update();
  expect(screen.queryByText("Funerária Exemplo")).toBeNull();
  expect(screen.queryByRole("button", { name: "Cadastrar filial" })).toBeNull();
  await waitFor(() => expect(requests).toHaveLength(2));
  expect(requests[0].signal.aborted).toBe(true);
  await act(() => requests[1].resolve(reply(200, { items: [
    { id: "B", legalName: "Empresa B", status: "suspended" },
  ] })));
  expect(await screen.findByText("Empresa B")).toBeVisible();
  expect(screen.getByText("Suspensa")).toBeVisible();
  expect(screen.getByText("Empresa selecionada")).toBeVisible();
  await act(() => requests[0].resolve(reply(200, { items: [{ id: "company", legalName: "Matriz A" }] })));
  expect(screen.queryByText("Matriz A")).toBeNull();
  await events.type(screen.getByLabelText("CNPJ da filial"), OTHER_ROOT);
  await events.type(screen.getByLabelText("Nome da filial"), "Filial B");
  await events.click(screen.getByRole("button", { name: "Cadastrar filial" }));
  expect(app.posts().map(([url]) => url)).toEqual([
    "/v1/identity/companies", "/v1/identity/companies/B/establishments",
  ]);
});


it.each(["outra-empresa", null])("preserva a matriz salva se o refresh devolve %s", async (companyId) => {
  let saved = false;
  const { onPromoted, posts, session } = setup({
    status: () => reply(200, { hasCompany: saved }),
    write: () => { saved = true; return reply(201, { companyId: "company" }); },
    promote: async (user) => {
      user.companyId = companyId;
      user.restricted = !companyId;
      return { user };
    },
  });
  const events = userEvent.setup();
  await fillMatriz(events);
  await events.click(screen.getByRole("button", { name: "Cadastrar matriz" }));
  expect(await screen.findByText(/cadastro já está salvo/)).toBeVisible();
  await events.click(screen.getByRole("button", { name: "Tentar atualizar a sessão" }));
  expect(await screen.findByText(/cadastro já está salvo/)).toBeVisible();
  expect(session.refreshNow).toHaveBeenCalledTimes(2);
  expect(screen.queryByText(/Sessão atualizada/)).toBeNull();
  expect(onPromoted).not.toHaveBeenCalled();
  expect(posts().map(([url]) => url)).toEqual(["/v1/identity/companies"]);
});

it("após remontar não confirma promoção sem o ID retornado pelo cadastro", async () => {
  let saved = false;
  let refreshes = 0;
  const app = setup({
    status: () => reply(200, { hasCompany: saved }),
    write: () => { saved = true; return reply(201, { companyId: "company" }); },
    promote: async (user) => {
      if (++refreshes === 2) {
        user.companyId = "outra-empresa";
        user.restricted = false;
      }
      return { user };
    },
  });
  const events = userEvent.setup();
  await fillMatriz(events);
  await events.click(screen.getByRole("button", { name: "Cadastrar matriz" }));
  await screen.findByText(/cadastro já está salvo/);
  app.remount();
  await events.click(await screen.findByRole("button", { name: "Tentar atualizar a sessão" }));
  expect(await screen.findByText(/cadastro já está salvo/)).toBeVisible();
  expect(screen.queryByText(/Sessão atualizada/)).toBeNull();
  expect(app.onPromoted).not.toHaveBeenCalled();
  expect(app.posts().map(([url]) => url)).toEqual(["/v1/identity/companies"]);
});


it.each(["duplo clique", "retry após sucesso"])("%s confirma a promoção de A uma vez", async (scenario) => {
  const settlements = [];
  let refreshes = 0;
  const app = setup({
    promote: (user) => {
      if (++refreshes === 1) return { user };
      return new Promise((resolve) => {
        settlements.push(() => {
          user.companyId = "company";
          user.restricted = false;
          resolve({ user });
        });
      });
    },
  });
  const events = userEvent.setup();
  await fillMatriz(events);
  await events.click(screen.getByRole("button", { name: "Cadastrar matriz" }));
  const retry = await screen.findByRole("button", { name: "Tentar atualizar a sessão" });
  act(() => {
    retry.click();
    if (scenario === "duplo clique") retry.click();
  });
  await act(async () => { settlements.forEach((settle) => settle()); });
  expect(await screen.findByText(/Sessão atualizada/)).toBeVisible();
  if (scenario === "retry após sucesso") await act(async () => {
    retry.click();
    settlements.slice(1).forEach((settle) => settle());
  });
  expect(app.session.refreshNow).toHaveBeenCalledTimes(2);
  expect(app.onPromoted.mock.calls).toEqual([["company"]]);
  expect(app.posts()).toHaveLength(1);
});

it.each([true, false])("ignora a resposta tardia de A com B ativa (created=%s)", async (withCreated) => {
  let saved = !withCreated;
  let resolveRefresh;
  const app = setup({
    status: () => reply(200, { hasCompany: saved }),
    write: () => { saved = true; return reply(201, { companyId: "company" }); },
    companies: [{ id: "B", legalName: "Empresa B" }],
    promote: () => new Promise((resolve) => { resolveRefresh = resolve; }),
  });
  const events = userEvent.setup();
  if (withCreated) {
    await fillMatriz(events);
    await events.click(screen.getByRole("button", { name: "Cadastrar matriz" }));
  } else {
    await events.click(await screen.findByRole("button", { name: "Tentar atualizar a sessão" }));
  }
  expect(app.session.refreshNow).toHaveBeenCalledTimes(1);
  app.user.companyId = "B";
  app.user.restricted = false;
  app.update();
  await screen.findByText("Empresa B");
  await act(async () => {
    resolveRefresh({ user: { ...app.user, companyId: "company" } });
    await app.session.refreshNow.mock.results[0].value;
  });
  expect(screen.queryByText(/Sessão atualizada|cadastro já está salvo/)).toBeNull();
  expect(app.onPromoted).toHaveBeenCalledTimes(0);
  expect(app.posts()).toHaveLength(withCreated ? 1 : 0);
});
