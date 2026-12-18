import { QueryClient, QueryClientProvider } from "@tanstack/preact-query";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/preact";
import { expect, it, vi } from "vitest";
import { CashTolerancePanel } from "@/modules/financeiro/CashTolerancePanel";
import { toleranceLabel } from "@/modules/financeiro/ToleranceSnapshot";
import { CaixaPanel } from "@/modules/financeiro/CaixaPanel";

const scope = { tenantId: "tenant", userId: "operator", companyId: "company" };
const rule = { id: "rule-a", scope: "session", company_id: null, point_id: null,
  amount_cents: 125, valid_from: "2026-12-17", valid_to: null, version: 3 };
const config = "finance:configure_cash_tolerance";

function fixture({ permissions = ["finance:read", config], granular = false, failure, items = [rule], companies } = {}) {
  const state = { granular };
  const user = { id: scope.userId, companyId: scope.companyId, effectivePermissions: permissions };
  const claims = btoa(JSON.stringify({ tenant_id: scope.tenantId, sub: user.id, company_id: scope.companyId }));
  const fetchImpl = vi.fn(async (url, init) => {
    const path = new URL(url);
    if (init.method !== "GET") {
      if (failure) return Response.json({ code: failure, message: "Mensagem bruta" }, { status: 409 });
      return Response.json(rule);
    }
    if (path.searchParams.has("company_id") && !state.granular) return Response.json({}, { status: 404 });
    return Response.json({ items, effective: { amount_cents: 125, level: "tenant" } });
  });
  const ctx = {
    apiBase: "https://example.test", fetchImpl,
    session: { currentUser: () => user, getAccessToken: () => "header." + claims + ".signature" },
    clientAPI: {
      listCashPoints: vi.fn().mockResolvedValue([{ id: "point-a", company_id: "company", name: "Balcão" }]),
      listCashSessions: vi.fn().mockResolvedValue({ items: [] }),
      ...(companies ? { listCompanies: vi.fn().mockResolvedValue({ items: companies, nextCursor: null }) } : {}),
    },
  };
  return { ctx, fetchImpl, state };
}

function mount(options) {
  const data = fixture(options);
  render(<QueryClientProvider client={new QueryClient()}><CashTolerancePanel ctx={data.ctx} scope={scope} /></QueryClientProvider>);
  return data;
}

it("mostra somente a regra da organização quando a configuração granular responde 404", async () => {
  const { fetchImpl } = mount();
  expect(await screen.findByText(/Tolerância efetiva:.*1,25.*Organização/)).toBeVisible();
  expect(screen.queryByLabelText("Origem da regra")).toBeNull();
  expect(fetchImpl.mock.calls.every(([url]) => /on_date=\d{4}-\d{2}-\d{2}/.test(url))).toBe(true);
});

it("usa apenas ponto da empresa ativa e não oferece ponto para lote", async () => {
  const { fetchImpl } = mount({ granular: true });
  const origin = await screen.findByLabelText("Origem da regra");
  await within(origin).findByRole("option", { name: "Balcão" });
  fireEvent.change(origin, { target: { value: "point-a" } });
  await waitFor(() => expect(fetchImpl.mock.calls.some(([url]) => url.includes("company_id=company&point_id=point-a"))).toBe(true));
  fireEvent.change(screen.getByLabelText("Operação"), { target: { value: "batch" } });
  expect(within(origin).queryByRole("option", { name: "Balcão" })).toBeNull();
});

it("cria regra com limite zero e vigência aberta explícita", async () => {
  const { fetchImpl } = mount({ items: [] });
  fireEvent.click(await screen.findByRole("button", { name: "Nova regra" }));
  const form = within(screen.getByRole("form", { name: "Nova regra" }));
  fireEvent.input(form.getByLabelText("Limite (R$)"), { target: { value: "0,00" } });
  fireEvent.input(form.getByLabelText("Início da vigência"), { target: { value: "2026-12-19" } });
  fireEvent.click(form.getByRole("button", { name: "Salvar" }));
  fireEvent.click(await screen.findByRole("button", { name: "Confirmar e salvar" }));
  await screen.findByText("Regra salva.");
  const [, sent] = fetchImpl.mock.calls.find(([, init]) => init.method === "POST");
  expect(JSON.parse(sent.body)).toEqual({ scope: "session", amount_cents: 0, valid_from: "2026-12-19", valid_to: null });
  await waitFor(() => expect(fetchImpl.mock.calls.some(([url]) => url.includes("on_date=2026-12-19"))).toBe(true));
});

it.each([
  [undefined, /Vigência mantida/],
  ["VERSION_CONFLICT", /A regra foi alterada/],
  ["CASH_TOLERANCE_OVERLAP", /regra sobreposta/],
])("envia a versão e o fim explícito, trata resposta %s", async (failure, message) => {
  const { fetchImpl } = mount({ failure });
  fireEvent.click(await screen.findByRole("button", { name: "Editar vigência" }));
  fireEvent.click(screen.getByRole("button", { name: "Salvar" }));
  fireEvent.click(await screen.findByRole("button", { name: "Confirmar e salvar" }));
  expect(await screen.findByText(message)).toBeVisible();
  expect(screen.queryByText("Mensagem bruta")).toBeNull();
  const [url, sent] = fetchImpl.mock.calls.find(([, init]) => init.method === "PATCH");
  expect(url).toMatch(/cash-tolerances\/rule-a$/);
  expect(JSON.parse(sent.body)).toEqual({ expected_version: 3, valid_to: null });
});

it("o leitor consulta as regras sem ver botões de escrita na organização", async () => {
  const { ctx } = fixture({ permissions: ["finance:read", "finance:write"] });
  render(<QueryClientProvider client={new QueryClient()}><CaixaPanel ctx={ctx} /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole("button", { name: "Tolerância" }));
  expect(await screen.findByText(/Tolerância efetiva:/)).toBeVisible();
  expect(screen.queryByRole("button", { name: "Nova regra" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Editar vigência" })).toBeNull();
  expect(screen.getByText(/não alterá-las/)).toBeVisible();
});

it("exibe vigência aberta sem texto truncado", async () => {
  mount();
  expect(await screen.findByText(/Desde 17\/12\/2026 · sem data final/)).toBeVisible();
  expect(screen.queryByText(/sem fim definido/)).toBeNull();
});

it("pede confirmação antes de gravar regra da organização e cancela sem enviar", async () => {
  const { fetchImpl } = mount({ items: [] });
  fireEvent.click(await screen.findByRole("button", { name: "Nova regra" }));
  const form = within(screen.getByRole("form", { name: "Nova regra" }));
  fireEvent.input(form.getByLabelText("Limite (R$)"), { target: { value: "50,00" } });
  fireEvent.input(form.getByLabelText("Início da vigência"), { target: { value: "2026-12-20" } });
  fireEvent.click(form.getByRole("button", { name: "Salvar" }));
  const group = within(await screen.findByRole("group", { name: "Confirmar regra da organização" }));
  expect(group.getByText(/todas as empresas que não têm regra própria/)).toBeVisible();
  expect(group.getByText(/50,00/)).toBeVisible();
  expect(group.getByText(/Desde 20\/12\/2026 · sem data final/)).toBeVisible();
  expect(fetchImpl.mock.calls.some(([, init]) => init.method === "POST")).toBe(false);
  fireEvent.click(group.getByRole("button", { name: "Voltar sem enviar" }));
  expect(fetchImpl.mock.calls.some(([, init]) => init.method === "POST")).toBe(false);
  // O botão da revisão sai da tela: o foco volta a Salvar, não ao body.
  await waitFor(() => expect(screen.getByRole("button", { name: "Salvar" })).toHaveFocus());
  fireEvent.click(screen.getByRole("button", { name: "Salvar" }));
  fireEvent.click(await screen.findByRole("button", { name: "Confirmar e salvar" }));
  await screen.findByText("Regra salva.");
  expect(fetchImpl.mock.calls.filter(([, init]) => init.method === "POST")).toHaveLength(1);
});

it("não envia para a organização quando o nível da empresa fica indisponível após abrir o formulário", async () => {
  const { fetchImpl, state } = mount({ granular: true, items: [] });
  const origin = await screen.findByLabelText("Origem da regra");
  fireEvent.change(origin, { target: { value: "company:company" } });
  fireEvent.click(await screen.findByRole("button", { name: "Nova regra" }));
  const form = within(screen.getByRole("form", { name: "Nova regra" }));
  fireEvent.input(form.getByLabelText("Limite (R$)"), { target: { value: "10,00" } });
  state.granular = false;
  fireEvent.click(form.getByRole("button", { name: "Salvar" }));
  expect(await screen.findByText(/nível desta regra deixou de estar disponível/)).toBeVisible();
  expect(fetchImpl.mock.calls.some(([, init]) => init.method === "POST")).toBe(false);
  expect(screen.getByRole("form", { name: "Nova regra" })).toBeVisible();
});

it("grava na empresa fixada ao abrir o formulário, com empresa A ativa e acesso somente em B", async () => {
  const companies = [{ id: "company", legalName: "Empresa A", cnpj: "**.***.***/0001-**" },
    { id: "company-b", legalName: "Empresa B", cnpj: "**.***.***/0002-**" }];
  const { fetchImpl } = mount({ granular: true, items: [], companies, permissions: ["finance:read", "context:read"] });
  const origin = await screen.findByLabelText("Origem da regra");
  await within(origin).findByRole("option", { name: /Empresa B/ });
  expect(screen.queryByRole("button", { name: "Nova regra" })).toBeNull();
  fireEvent.change(origin, { target: { value: "company:company-b" } });
  fireEvent.click(await screen.findByRole("button", { name: "Nova regra" }));
  const form = within(screen.getByRole("form", { name: "Nova regra" }));
  expect(form.getByText(/Alcance da regra: Empresa B/)).toBeVisible();
  fireEvent.input(form.getByLabelText("Limite (R$)"), { target: { value: "5,00" } });
  fireEvent.click(form.getByRole("button", { name: "Salvar" }));
  await screen.findByText("Regra salva.");
  const [, sent] = fetchImpl.mock.calls.find(([, init]) => init.method === "POST");
  expect(JSON.parse(sent.body)).toMatchObject({ scope: "session", company_id: "company-b", amount_cents: 500 });
  expect(screen.queryByText(/[0-9a-f]{8}-[0-9a-f]{4}/)).toBeNull();
});

it("distingue legado, zero sem regra e origem vigente", () => {
  expect(toleranceLabel(null, null)).toBe("Sem registro");
  expect(toleranceLabel(0n, "none")).toMatch(/0,00.*Sem regra vigente/);
  expect(toleranceLabel(125n, "tenant")).toMatch(/1,25.*Organização/);
});

it("mantém paridade pt-BR e es-419 nos textos de tolerância movidos para o catálogo", async () => {
  const pt = (await import("@/locales/finance-cash-tolerance.pt-BR.json")).default;
  const finance = (await import("@/locales/finance.pt-BR.json")).default;
  const es = (await import("@/locales/finance.es-419.json")).default;
  const keys = Object.keys(pt).filter((key) => /tolerance\.(level|unrecorded|applied|author_indeterminate|open)/.test(key))
    .concat(["finance.cash.author_indeterminate", "finance.cash.self_approval"]);
  expect(keys.length).toBeGreaterThanOrEqual(9);
  for (const key of keys) expect(es[key], key).toBeTruthy();
  expect(finance["finance.cash.self_approval"]).toBeTruthy();
});
