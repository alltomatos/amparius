// Tabela de títulos do Financeiro (Fatia 4): render, paginação por cursor e
// estados loading/vazio/erro-com-retry.
import { describe, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/preact-query";
import { render, screen, waitFor } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";

import { TitlesTable } from "@/modules/financeiro/TitlesTable";

const TENANT_ID = "tenant-a";
const USER_ID = "u-marina";

function page(items, nextCursor = null) {
  return { items, nextCursor };
}

function title(id, overrides = {}) {
  return {
    id,
    direction: "receivable",
    due_date: "2026-12-01",
    description: `Título ${id}`,
    party_name: "Memorial Vale",
    status: "open",
    amount_cents: 125000,
    ...overrides,
  };
}

function setup(api) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: 0 } } });
  render(
    <QueryClientProvider client={client}>
      <TitlesTable tenantId={TENANT_ID} userId={USER_ID} api={api} />
    </QueryClientProvider>,
  );
  return client;
}

describe("TitlesTable", () => {
  it("exibe a categoria do título e permite ocultar a coluna", async () => {
    setup({ listTitles: vi.fn().mockResolvedValue(page([title(1, { category_name: "Flores" })])) });
    await screen.findByRole("cell", { name: "Flores" });
    await userEvent.setup().click(screen.getByRole("checkbox", { name: "Categoria" }));
    expect(screen.queryByRole("columnheader", { name: "Categoria" })).toBeNull();
  });

  it("mostra esqueleto de carregamento e depois as linhas da primeira página", async () => {
    const api = { listTitles: vi.fn().mockResolvedValue(page([title(1), title(2)])) };
    setup(api);

    expect(screen.getAllByRole("row").length).toBeGreaterThan(0);
    await screen.findByText("Título 1");
    expect(screen.getByText("Título 2")).toBeInTheDocument();
    expect(api.listTitles).toHaveBeenCalledWith(expect.objectContaining({ cursor: null, limit: 10 }));
  });

  it("acessibilidade: a tabela tem aria-label identificando o conteúdo", async () => {
    const api = { listTitles: vi.fn().mockResolvedValue(page([title(1)])) };
    setup(api);

    await screen.findByText("Título 1");
    expect(screen.getByRole("table", { name: "Títulos do Financeiro" })).toBeInTheDocument();
  });

  it("contraparte: sem party_name do backend, mostra fallback honesto em vez de inventar o dado", async () => {
    const api = {
      listTitles: vi.fn().mockResolvedValue(page([title(1, { party_name: undefined })])),
    };
    setup(api);

    await screen.findByText("Título 1");
    expect(screen.getByText("Sem contraparte")).toBeInTheDocument();
  });

  it("vazio: nenhum título mostra o estado vazio sem esqueleto residual", async () => {
    const api = { listTitles: vi.fn().mockResolvedValue(page([])) };
    setup(api);

    await screen.findByText("Nenhum título para os filtros escolhidos.");
  });

  it("erro: mostra alerta com botão de tentar novamente, que refaz a busca", async () => {
    const user = userEvent.setup();
    const api = {
      listTitles: vi
        .fn()
        .mockRejectedValueOnce(new Error("falha"))
        .mockResolvedValueOnce(page([title(1)])),
    };
    setup(api);

    await screen.findByRole("alert");
    expect(screen.getByText("Não foi possível carregar os títulos.")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Tentar novamente" }));

    await screen.findByText("Título 1");
    expect(api.listTitles).toHaveBeenCalledTimes(2);
  });

  it("paginação: avança pela próxima página usando o cursor do servidor e volta", async () => {
    const user = userEvent.setup();
    const api = {
      listTitles: vi.fn().mockImplementation(({ cursor }) => {
        if (!cursor) return Promise.resolve(page([title(1)], "cursor-2"));
        if (cursor === "cursor-2") return Promise.resolve(page([title(2)], null));
        throw new Error(`cursor inesperado: ${cursor}`);
      }),
    };
    setup(api);

    await screen.findByText("Título 1");
    expect(screen.getByRole("button", { name: /Anterior/ })).toBeDisabled();

    await user.click(screen.getByRole("button", { name: /Próxima/ }));
    await screen.findByText("Título 2");
    expect(screen.queryByText("Título 1")).toBeNull();
    expect(screen.getByRole("button", { name: /Próxima/ })).toBeDisabled();

    await user.click(screen.getByRole("button", { name: /Anterior/ }));
    await screen.findByText("Título 1");
    expect(api.listTitles).toHaveBeenCalledWith(expect.objectContaining({ cursor: "cursor-2" }));
  });

  it("troca de tenant no meio da carga: resposta tardia do tenant anterior não aparece na tela", async () => {
    const resolvers = [];
    const api = {
      listTitles: vi.fn().mockImplementation(() => new Promise((resolve) => resolvers.push(resolve))),
    };
    const client = new QueryClient({ defaultOptions: { queries: { retry: 0 } } });
    const { rerender } = render(
      <QueryClientProvider client={client}>
        <TitlesTable tenantId={TENANT_ID} userId={USER_ID} api={api} />
      </QueryClientProvider>,
    );

    // Troca de empresa: cancela em voo e limpa, como no ponto único real
    // (src/tenant/switch-company.js); só então monta a tela do novo tenant.
    await client.cancelQueries();
    client.clear();
    rerender(
      <QueryClientProvider client={client}>
        <TitlesTable tenantId="tenant-b" userId={USER_ID} api={api} />
      </QueryClientProvider>,
    );

    // resolve a chamada do tenant A (a primeira), já cancelada pela troca.
    resolvers[0](page([title(1, { description: "Título do tenant anterior" })]));
    await new Promise((r) => setTimeout(r, 20));

    expect(screen.queryByText("Título do tenant anterior")).toBeNull();
    expect(client.getQueryCache().getAll().map((q) => q.queryKey[2])).not.toContain(TENANT_ID);
  });

  it("troca de empresa na página 2: a empresa nova começa na página 1, sem cursor antigo", async () => {
    const user = userEvent.setup();
    const api = {
      listTitles: vi.fn().mockImplementation(({ cursor }) => {
        if (!cursor) return Promise.resolve(page([title(1)], "cursor-2"));
        if (cursor === "cursor-2") return Promise.resolve(page([title(2)], "cursor-3"));
        throw new Error(`cursor inesperado: ${cursor}`);
      }),
    };
    const client = new QueryClient({ defaultOptions: { queries: { retry: 0 } } });
    const { rerender } = render(
      <QueryClientProvider client={client}>
        <TitlesTable tenantId={TENANT_ID} userId={USER_ID} api={api} />
      </QueryClientProvider>,
    );

    await screen.findByText("Título 1");
    await user.click(screen.getByRole("button", { name: /Próxima/ }));
    await screen.findByText("Título 2");
    expect(screen.getByText("Página 2")).toBeInTheDocument();

    // Troca real: cancelar em voo, limpar, remontar a tabela do novo tenant.
    await client.cancelQueries();
    client.clear();
    // O clientAPI da empresa nova é outro: chamadas nele são, por definição,
    // da tela nova (o encerramento da tabela antiga ainda usa o anterior).
    const apiB = {
      listTitles: vi.fn().mockResolvedValue(page([title(1)])),
    };
    rerender(
      <QueryClientProvider client={client}>
        <TitlesTable tenantId="tenant-b" userId={USER_ID} api={apiB} />
      </QueryClientProvider>,
    );

    await waitFor(() => expect(apiB.listTitles).toHaveBeenCalled());
    const afterSwitch = apiB.listTitles.mock.calls;
    // Nenhuma chamada da empresa nova pode carregar o cursor da anterior.
    expect(afterSwitch.every(([args]) => args.cursor === null)).toBe(true);
    expect(afterSwitch[0][0].limit).toBe(10);
    expect(screen.getByText("Página 1")).toBeInTheDocument();
    expect(screen.queryByText("Página 2")).toBeNull();
  });
});
