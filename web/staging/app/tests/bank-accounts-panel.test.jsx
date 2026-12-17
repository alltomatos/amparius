import { fireEvent, render, screen, waitFor, within } from "@testing-library/preact";
import { beforeEach, expect, it, vi } from "vitest";
import BankAccountsPanel from "../src/modules/financeiro/BankAccountsPanel.jsx";
import { getQueryClient } from "../src/tenant/query.js";

const account = {
  id: "11111111-1111-4111-8111-111111111111", company_id: "a", name: "Conta corrente matriz",
  kind: "checking", bank_code: "001", branch: "1234", account_number: "56789-0",
  status: "active", opening_balance_cents: 250000n, opening_balance_at: "2026-12-16", version: 1,
};

function fixture({ listBankAccounts, createBankAccount, companyIds = [], permissions = ["finance:read", "finance:write"] } = {}) {
  const user = {
    id: "user", companyId: "a", financeCompanyIds: companyIds, effectivePermissions: permissions,
  };
  return {
    session: {
      currentUser: () => user,
      getAccessToken: () => "." + btoa(JSON.stringify({ tenant_id: "tenant", sub: user.id, company_id: user.companyId })) + ".",
    },
    clientAPI: {
      listBankAccounts: listBankAccounts || vi.fn().mockResolvedValue({ items: [account], next_offset: null }),
      createBankAccount: createBankAccount || vi.fn().mockResolvedValue({ ...account, id: "created" }),
    },
  };
}

beforeEach(() => getQueryClient().clear());

it("lista contas da empresa ativa com tipo, dados bancários, saldo, data e marcações", async () => {
  const legacy = { ...account, id: "22222222-2222-4222-8222-222222222222", name: "Caixa antigo",
    kind: "cash", bank_code: null, branch: null, account_number: null, status: "inactive", opening_balance_at: null };
  const ctx = fixture({ listBankAccounts: vi.fn().mockResolvedValue({ items: [account, legacy], next_offset: null }) });
  render(<BankAccountsPanel ctx={ctx} active />);
  expect(await screen.findByText("Conta corrente matriz")).toBeVisible();
  expect(screen.getByText("Conta corrente")).toBeVisible();
  expect(screen.getByText("Banco 001 · Ag. 1234 · Conta 56789-0")).toBeVisible();
  expect(screen.getAllByText(/R\$\s2\.500,00/)).toHaveLength(2);
  expect(screen.getByText("16/12/2026")).toBeVisible();
  expect(screen.getByText("Ativa")).toBeVisible();
  expect(screen.getByText("Caixa (legado)")).toBeVisible();
  expect(screen.getByText("Sem data — fora da projeção")).toBeVisible();
  expect(screen.getByText("Inativa")).toBeVisible();
  expect(screen.queryByText(/11111111|22222222/)).not.toBeInTheDocument();
  const call = ctx.clientAPI.listBankAccounts.mock.calls[0];
  expect(call[0]).toEqual({ company_id: "a", limit: 50, offset: 0 });
});

it("oculta a criação sem finance:write e nega a aba sem finance:read", async () => {
  const readOnly = fixture({ permissions: ["finance:read"] });
  const { unmount } = render(<BankAccountsPanel ctx={readOnly} active />);
  await screen.findByText("Conta corrente matriz");
  expect(screen.queryByRole("button", { name: "Nova conta bancária" })).toBeNull();
  unmount();
  const denied = fixture({ permissions: [] });
  render(<BankAccountsPanel ctx={denied} active />);
  expect(screen.getByRole("alert")).toHaveTextContent("Você não tem permissão");
  expect(denied.clientAPI.listBankAccounts).not.toHaveBeenCalled();
});

it("mostra erro fechado de limite sem exibir Linhas parciais", async () => {
  const ctx = fixture({
    listBankAccounts: vi.fn().mockRejectedValue({ status: 409, code: "FINANCE_AMOUNT_LIMIT_EXCEEDED" }),
  });
  render(<BankAccountsPanel ctx={ctx} active />);
  expect(await screen.findByRole("alert")).toHaveTextContent("saldo legado acima do limite");
  expect(screen.queryByRole("table")).toBeNull();
});

it("cria conta na empresa ativa e preserva corpo e chave em retry após 503", async () => {
  const createBankAccount = vi.fn().mockRejectedValueOnce({ status: 503 })
    .mockResolvedValueOnce({ ...account, id: "created" });
  const ctx = fixture({ createBankAccount });
  render(<BankAccountsPanel ctx={ctx} active />);
  fireEvent.click(await screen.findByRole("button", { name: "Nova conta bancária" }));
  const dialog = within(await screen.findByRole("dialog"));
  fireEvent.input(dialog.getByLabelText("Nome da conta"), { target: { value: "  Conta nova  " } });
  fireEvent.change(dialog.getByLabelText("Tipo de conta"), { target: { value: "savings" } });
  fireEvent.input(dialog.getByLabelText("Código do banco (opcional)"), { target: { value: " 001 " } });
  fireEvent.input(dialog.getByLabelText("Agência (opcional)"), { target: { value: " 1234 " } });
  fireEvent.input(dialog.getByLabelText("Número da conta (opcional)"), { target: { value: " 000123-4 " } });
  fireEvent.input(dialog.getByLabelText("Saldo inicial (R$)"), { target: { value: "0,00" } });
  fireEvent.input(dialog.getByLabelText("Data do saldo inicial"), { target: { value: "2027-01-15" } });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  expect(await dialog.findByRole("alert")).toHaveTextContent("temporariamente indisponível");
  expect(dialog.getByLabelText("Nome da conta")).toBeDisabled();
  fireEvent.click(dialog.getByRole("button", { name: "Tentar novamente" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(await screen.findByRole("status")).toHaveTextContent("Conta bancária criada");
  expect(createBankAccount).toHaveBeenCalledTimes(2);
  expect(createBankAccount.mock.calls[1]).toEqual(createBankAccount.mock.calls[0]);
  expect(createBankAccount.mock.calls[0]).toEqual([{
    company_id: "a", name: "Conta nova", kind: "savings", bank_code: "001", branch: "1234",
    account_number: "000123-4", opening_balance_cents: 0n, opening_balance_at: "2027-01-15",
  }, expect.any(String)]);
});

it.each([
  [{ status: 409, code: "BANK_ACCOUNT_DUPLICATE" }, /mesmo banco, agência e número/],
  [{ status: 409, code: "FINANCE_COMPANY_MISMATCH", details: { company_id: "a" } }, /empresa ativa mudou/],
  [{ status: 409, code: "FINANCE_AMOUNT_LIMIT_EXCEEDED" }, /excede o limite monetário/],
  [{ status: 409, code: "IDEMPOTENCY_CONFLICT" }, /conflitou com outro cadastro/],
  [{ status: 403, code: "FINANCE_SCOPE_DENIED" }, /não tem permissão para cadastrar/],
  [{ status: 404, code: "FINANCE_REFERENCE_NOT_FOUND" }, /Empresa não encontrada/],
  [{ status: 400, code: "VALIDATION_ERROR" }, /Confira os dados/],
])("traduz erro de criação %j", async (error, message) => {
  const ctx = fixture({ createBankAccount: vi.fn().mockRejectedValue(error) });
  render(<BankAccountsPanel ctx={ctx} active />);
  fireEvent.click(await screen.findByRole("button", { name: "Nova conta bancária" }));
  const dialog = within(await screen.findByRole("dialog"));
  fireEvent.input(dialog.getByLabelText("Nome da conta"), { target: { value: "Conta" } });
  fireEvent.input(dialog.getByLabelText("Saldo inicial (R$)"), { target: { value: "10,00" } });
  fireEvent.input(dialog.getByLabelText("Data do saldo inicial"), { target: { value: "2026-12-17" } });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  expect(await dialog.findByRole("alert")).toHaveTextContent(message);
});

it("valida saldo/limite e nome antes de chamar a API e devolve foco ao fechar com Esc", async () => {
  const ctx = fixture();
  render(<BankAccountsPanel ctx={ctx} active />);
  const trigger = await screen.findByRole("button", { name: "Nova conta bancária" });
  trigger.focus();
  fireEvent.click(trigger);
  const dialog = within(await screen.findByRole("dialog"));
  fireEvent.input(dialog.getByLabelText("Nome da conta"), { target: { value: "Conta" } });
  fireEvent.input(dialog.getByLabelText("Saldo inicial (R$)"), { target: { value: "10000000000000,00" } });
  fireEvent.input(dialog.getByLabelText("Data do saldo inicial"), { target: { value: "2026-12-17" } });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  expect(await dialog.findByRole("alert")).toHaveTextContent("Confira os dados");
  expect(ctx.clientAPI.createBankAccount).not.toHaveBeenCalled();
  fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  await waitFor(() => expect(trigger).toHaveFocus());
});

it("consulta a empresa selecionada e orienta a troca da empresa ativa para cadastrar", async () => {
  const listBankAccounts = vi.fn().mockImplementation(async ({ company_id }) => ({
    items: [{ ...account, company_id, name: "Conta " + company_id }], next_offset: null,
  }));
  render(<BankAccountsPanel ctx={fixture({ listBankAccounts, companyIds: ["a", "b"] })} active />);
  await screen.findByText("Conta a");
  fireEvent.change(screen.getByLabelText("Empresa"), { target: { value: "b" } });
  expect(await screen.findByText("Conta b")).toBeVisible();
  expect(screen.queryByText("Conta a")).toBeNull();
  expect(screen.getByRole("button", { name: "Nova conta bancária" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "Nova conta bancária" })).toHaveAccessibleDescription(/Troque a empresa ativa/);
  expect(screen.getByText(/Troque a empresa ativa/)).toBeVisible();
  expect(listBankAccounts.mock.calls.map(([params]) => params)).toEqual([
    { company_id: "a", limit: 50, offset: 0 }, { company_id: "b", limit: 50, offset: 0 },
  ]);
});

it("oculta toda a tabela quando a segunda página retorna erro de limite", async () => {
  const listBankAccounts = vi.fn()
    .mockResolvedValueOnce({ items: [account], next_offset: 50 })
    .mockRejectedValue({ status: 409, code: "FINANCE_AMOUNT_LIMIT_EXCEEDED" });
  render(<BankAccountsPanel ctx={fixture({ listBankAccounts })} active />);
  expect(await screen.findByText(account.name)).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: /Carregar mais/ }));
  expect(await screen.findByRole("alert")).toHaveTextContent("saldo legado acima do limite");
  expect(screen.queryByRole("table")).toBeNull();
  expect(listBankAccounts.mock.calls[1][0].offset).toBe(50);
});

it.each([
  [{ status: 403, code: "FINANCE_SCOPE_DENIED" }, /Seu escopo financeiro/],
  [{ status: 503 }, /temporariamente indisponível/],
])("distingue erros de listagem %j", async (error, message) => {
  render(<BankAccountsPanel ctx={fixture({ listBankAccounts: vi.fn().mockRejectedValue(error) })} active />);
  expect(await screen.findByRole("alert")).toHaveTextContent(message);
});
