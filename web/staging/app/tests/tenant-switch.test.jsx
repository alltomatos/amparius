// Isolamento por tenant (ADR 0052, decisão 5) — cinco casos obrigatórios:
// (a) sequencial, (b) corrida com promise do tenant A resolvida DEPOIS da troca,
// (c) controle negativo SEM clear (prova que o teste detecta o vazamento),
// (d) spy da ordem cancelar -> limpar,
// (e) COMPANY_NOT_ALLOWED: empresa não muda, cache não limpa, erro visível.
import { useState } from "preact/hooks";
import { describe, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider, useQuery, useQueryClient } from "@tanstack/preact-query";
import { render, screen, waitFor } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";

import {
  clearTenantCache,
  financeTitlesKey,
  switchTenant,
  switchTenantWithoutClear,
} from "@/tenant/query";
import { switchCompanyTenant } from "@/tenant/switch-company";
import { TenantSwitcher } from "@/TenantSwitcher";

const USER = { id: "u-marina" };
const TENANT_A = { id: "tenant-a", token: "token-a", name: "Memorial Vale", legalName: "Memorial Vale" };
const TENANT_B = { id: "tenant-b", token: "token-b", name: "Horizonte", legalName: "Horizonte" };

function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function tenantResponse(tenant) {
  return {
    items: [
      {
        id: `${tenant.id}-1`,
        direction: "receivable",
        due_date: "2026-12-01",
        description: `Título do tenant ${tenant.id}`,
        party_name: tenant.name,
        status: "open",
        amount_cents: 125000,
      },
    ],
    next_cursor: null,
  };
}

function Probe({ api, switcher }) {
  const client = useQueryClient();
  const [tenant, setTenant] = useState(TENANT_A);

  const query = useQuery({
    queryKey: financeTitlesKey({
      tenantId: tenant.id,
      userId: USER.id,
      direction: "receivable",
      status: "all",
      pageIndex: 0,
      pageSize: 10,
    }),
    queryFn: () => api.listTitles({ token: tenant.token, limit: 10 }),
  });

  return (
    <div>
      <span data-testid="tenant">{tenant.name}</span>
      <button type="button" onClick={() => switcher(client, () => setTenant(TENANT_B))}>
        Trocar para B
      </button>
      <ul>
        {(query.data?.items ?? []).map((item) => (
          <li key={item.id}>{item.description}</li>
        ))}
      </ul>
    </div>
  );
}

function setup(api, switcher) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: 0 } } });
  render(
    <QueryClientProvider client={client}>
      <Probe api={api} switcher={switcher} />
    </QueryClientProvider>,
  );
  return client;
}

function cacheTenants(client) {
  return client
    .getQueryCache()
    .getAll()
    .map((query) => query.queryKey[2]);
}

describe("isolamento por tenant", () => {
  it("(a) sequencial: ao trocar, nada do tenant anterior fica na tela nem no cache", async () => {
    const user = userEvent.setup();
    const api = {
      listTitles: async ({ token }) => tenantResponse(token === TENANT_A.token ? TENANT_A : TENANT_B),
    };
    const client = setup(api, switchTenant);

    await screen.findByText("Título do tenant tenant-a");
    expect(cacheTenants(client)).toContain("tenant-a");

    await user.click(screen.getByRole("button", { name: "Trocar para B" }));

    await screen.findByText("Título do tenant tenant-b");
    expect(screen.queryByText("Título do tenant tenant-a")).toBeNull();
    expect(screen.getByTestId("tenant").textContent).toBe("Horizonte");
    expect(cacheTenants(client)).not.toContain("tenant-a");
  });

  it("(b) corrida: promise do A resolvida depois da troca não aparece na tela nem repopula o cache", async () => {
    const user = userEvent.setup();
    const a = deferred();
    const b = deferred();
    const api = { listTitles: ({ token }) => (token === TENANT_A.token ? a.promise : b.promise) };
    const client = setup(api, switchTenant);

    await user.click(screen.getByRole("button", { name: "Trocar para B" }));
    expect(screen.getByTestId("tenant").textContent).toBe("Horizonte");

    b.resolve(tenantResponse(TENANT_B));
    await screen.findByText("Título do tenant tenant-b");

    // A responde atrasada: cancelQueries já rejeitou, nada entra no cache.
    a.resolve(tenantResponse(TENANT_A));
    await new Promise((resolve) => setTimeout(resolve, 20));

    expect(screen.queryByText("Título do tenant tenant-a")).toBeNull();
    expect(cacheTenants(client)).not.toContain("tenant-a");
    expect(cacheTenants(client)).toEqual(["tenant-b"]);
  });

  it("(c) controle negativo sem clear: o tenant A continua no cache e a asserção acima detecta", async () => {
    const user = userEvent.setup();
    const a = deferred();
    const b = deferred();
    const api = { listTitles: ({ token }) => (token === TENANT_A.token ? a.promise : b.promise) };
    const client = setup(api, switchTenantWithoutClear);

    await user.click(screen.getByRole("button", { name: "Trocar para B" }));
    b.resolve(tenantResponse(TENANT_B));
    await screen.findByText("Título do tenant tenant-b");

    a.resolve(tenantResponse(TENANT_A));
    await waitFor(() => expect(cacheTenants(client)).toContain("tenant-a"));

    // Sem limpar o cache, o tenant A sobrevive à troca: é o vazamento que o
    // caso (b) assere e que clearTenantCache corrige.
    expect(cacheTenants(client)).toContain("tenant-a");
    expect(screen.queryByText("Título do tenant tenant-a")).toBeNull();
  });

  it("(d) a ordem é cancelar as queries em voo ANTES de limpar o cache", async () => {
    const client = new QueryClient();
    const order = [];
    client.cancelQueries = () =>
      new Promise((resolve) => {
        setTimeout(() => {
          order.push("cancel");
          resolve();
        }, 0);
      });
    client.clear = () => order.push("clear");

    await clearTenantCache(client);

    expect(order).toEqual(["cancel", "clear"]);
  });

  it("(e) COMPANY_NOT_ALLOWED: empresa não muda, cache não limpa e o erro fica visível", async () => {
    const user = userEvent.setup();
    const client = new QueryClient();
    client.setQueryData(
      financeTitlesKey({
        tenantId: TENANT_A.id,
        userId: USER.id,
        direction: "receivable",
        status: "all",
        pageIndex: 0,
        pageSize: 10,
      }),
      tenantResponse(TENANT_A),
    );

    const onCompanyChanged = vi.fn();
    const controller = {
      loadCompanies: async () => [TENANT_A, TENANT_B],
      listCompanies: () => [TENANT_A, TENANT_B],
      switchTo: async () => ({ ok: false, code: "COMPANY_NOT_ALLOWED" }),
    };

    render(
      <QueryClientProvider client={client}>
        <TenantSwitcher
          controller={controller}
          client={client}
          user={{ email: "marina@exemplo.test" }}
          activeCompanyId={TENANT_A.id}
          onCompanyChanged={onCompanyChanged}
          onLogout={() => {}}
        />
      </QueryClientProvider>,
    );

    const select = await screen.findByLabelText("Trocar de empresa");
    await waitFor(() => expect(select.value).toBe(TENANT_A.id));

    await user.selectOptions(select, TENANT_B.id);

    await waitFor(() => expect(screen.getByRole("alert"))
      .toHaveTextContent("Você não tem acesso à empresa escolhida. A empresa anterior continua ativa."));
    expect(screen.queryByText("COMPANY_NOT_ALLOWED")).toBeNull();
    expect(select.value).toBe(TENANT_A.id);
    expect(onCompanyChanged).not.toHaveBeenCalled();
    expect(cacheTenants(client)).toContain(TENANT_A.id);
  });

  it.each([
    ["REFRESH_INVALID", "Sua sessão expirou. Entre novamente."],
    ["ERRO_DESCONHECIDO", "Não foi possível trocar de empresa. Tente novamente."],
  ])("mostra mensagem amigável para %s, sem código cru", async (code, message) => {
    const user = userEvent.setup();
    const client = new QueryClient();
    const controller = {
      loadCompanies: async () => [TENANT_A, TENANT_B],
      listCompanies: () => [TENANT_A, TENANT_B],
      switchTo: async () => ({ ok: false, code }),
    };
    render(
      <QueryClientProvider client={client}>
        <TenantSwitcher
          controller={controller}
          client={client}
          user={{ email: "marina@exemplo.test" }}
          activeCompanyId={TENANT_A.id}
          onCompanyChanged={() => {}}
          onLogout={() => {}}
        />
      </QueryClientProvider>,
    );
    const select = await screen.findByLabelText("Trocar de empresa");
    await waitFor(() => expect(select.value).toBe(TENANT_A.id));
    await user.selectOptions(select, TENANT_B.id);
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent(message));
    expect(screen.queryByText(code)).toBeNull();
  });

  it("falha ao carregar a lista com 403 mostra falta de permissão, não erro de troca", async () => {
    const client = new QueryClient();
    const loadCompanies = vi.fn().mockRejectedValue(
      Object.assign(new Error("sem permissão"), { status: 403, code: "PERMISSION_DENIED" }),
    );
    const controller = {
      loadCompanies,
      listCompanies: () => [],
      switchTo: async () => ({ ok: true }),
    };
    render(
      <QueryClientProvider client={client}>
        <TenantSwitcher
          controller={controller}
          client={client}
          user={{ email: "marina@exemplo.test" }}
          activeCompanyId={TENANT_A.id}
          onCompanyChanged={() => {}}
          onLogout={() => {}}
        />
      </QueryClientProvider>,
    );

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Sem permissão para listar as empresas da sua conta.");
    expect(screen.queryByText("Não foi possível trocar de empresa. Tente novamente.")).toBeNull();
    expect(screen.queryByLabelText("Trocar de empresa")).toBeNull();
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    expect(loadCompanies).toHaveBeenCalledTimes(1);
  });

  it("falha de rede/servidor ao carregar a lista mostra erro de carregamento, não de troca", async () => {
    const client = new QueryClient();
    const loadCompanies = vi.fn().mockRejectedValue(
      Object.assign(new Error("indisponível"), { status: 503, code: "UNAVAILABLE" }),
    );
    const controller = {
      loadCompanies,
      listCompanies: () => [],
      switchTo: async () => ({ ok: true }),
    };
    render(
      <QueryClientProvider client={client}>
        <TenantSwitcher
          controller={controller}
          client={client}
          user={{ email: "marina@exemplo.test" }}
          activeCompanyId={TENANT_A.id}
          onCompanyChanged={() => {}}
          onLogout={() => {}}
        />
      </QueryClientProvider>,
    );

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Não foi possível carregar a lista de empresas. Tente novamente.");
    expect(screen.queryByText("Não foi possível trocar de empresa. Tente novamente.")).toBeNull();
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    expect(loadCompanies).toHaveBeenCalledTimes(1);
  });

  it("R3: SESSION_CLOSED continua silencioso no seletor", async () => {
    const user = userEvent.setup();
    const client = new QueryClient();
    const controller = {
      loadCompanies: async () => [TENANT_A, TENANT_B],
      listCompanies: () => [TENANT_A, TENANT_B],
      switchTo: async () => { throw Object.assign(new Error("sessão encerrada"), { code: "SESSION_CLOSED" }); },
    };
    render(
      <QueryClientProvider client={client}>
        <TenantSwitcher
          controller={controller}
          client={client}
          user={{ email: "marina@exemplo.test" }}
          activeCompanyId={TENANT_A.id}
          onCompanyChanged={() => {}}
          onLogout={() => {}}
        />
      </QueryClientProvider>,
    );
    const select = await screen.findByLabelText("Trocar de empresa");
    await waitFor(() => expect(select.value).toBe(TENANT_A.id));
    await user.selectOptions(select, TENANT_B.id);
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByText("SESSION_CLOSED")).toBeNull();
    expect(select.value).toBe(TENANT_A.id);
  });

  it("(f) sinaliza loading antes, troca, limpa o cache e só então ativa o novo tenant", async () => {
    const client = new QueryClient();
    const order = [];
    client.cancelQueries = async () => {
      order.push("cancel");
    };
    client.clear = () => order.push("clear");

    const result = await switchCompanyTenant({
      client,
      companyId: TENANT_B.id,
      switchTo: async (companyId) => {
        order.push(`switch:${companyId}`);
        return { ok: true };
      },
      onBeforeSwitch: () => order.push("loading"),
      onSwitched: (companyId) => order.push(`activate:${companyId}`),
    });

    expect(order).toEqual(["loading", `switch:${TENANT_B.id}`, "cancel", "clear", `activate:${TENANT_B.id}`]);
    expect(result.ok).toBe(true);
  });

  it("(g) recusa não limpa o cache, não ativa e devolve o código do servidor", async () => {
    const client = new QueryClient();
    const order = [];
    client.cancelQueries = async () => order.push("cancel");
    client.clear = () => order.push("clear");

    const rejected = [];
    const result = await switchCompanyTenant({
      client,
      companyId: TENANT_B.id,
      switchTo: async () => ({ ok: false, code: "COMPANY_NOT_ALLOWED" }),
      onBeforeSwitch: () => order.push("loading"),
      onSwitched: () => order.push("activate"),
      onRejected: (outcome) => rejected.push(outcome.code),
    });

    expect(order).toEqual(["loading"]);
    expect(rejected).toEqual(["COMPANY_NOT_ALLOWED"]);
    expect(result.ok).toBe(false);
  });

  it("(h) durante a troca o seletor fica desabilitado e o tenant só muda após o clear", async () => {
    const user = userEvent.setup();
    const client = new QueryClient();
    const clearSpy = vi.spyOn(client, "clear");
    const gate = deferred();

    const controller = {
      loadCompanies: async () => [TENANT_A, TENANT_B],
      listCompanies: () => [TENANT_A, TENANT_B],
      switchTo: () => gate.promise,
    };

    render(
      <QueryClientProvider client={client}>
        <TenantSwitcher
          controller={controller}
          client={client}
          user={{ email: "marina@exemplo.test" }}
          activeCompanyId={TENANT_A.id}
          onCompanyChanged={() => {}}
          onLogout={() => {}}
        />
      </QueryClientProvider>,
    );

    const select = await screen.findByLabelText("Trocar de empresa");
    await waitFor(() => expect(select.value).toBe(TENANT_A.id));

    await user.selectOptions(select, TENANT_B.id);

    // Janela de um frame fechada: marcado loading antes de o switchTo resolver,
    // e o valor exibido ainda é a empresa anterior.
    expect(select).toBeDisabled();
    expect(select.value).toBe(TENANT_A.id);

    gate.resolve({ ok: true });

    await waitFor(() => expect(select.value).toBe(TENANT_B.id));
    expect(select).toBeEnabled();
    expect(clearSpy).toHaveBeenCalledTimes(1);
  });

  it("(i) troca 'bem-sucedida' que deixa a sessão na empresa antiga é recusada e preserva o cache", async () => {
    const client = new QueryClient();
    client.setQueryData(
      financeTitlesKey({
        tenantId: TENANT_A.id,
        userId: USER.id,
        direction: "receivable",
        status: "all",
        pageIndex: 0,
        pageSize: 10,
      }),
      tenantResponse(TENANT_A),
    );
    const clearSpy = vi.spyOn(client, "clear");
    const activated = [];
    const rejected = [];

    // Simula o defeito P1.2: switchTo devolve ok:true, mas a sessão continua
    // na empresa A (refresh preventivo em voo reaproveitado).
    const result = await switchCompanyTenant({
      client,
      companyId: TENANT_B.id,
      switchTo: async () => ({ ok: true }),
      currentCompanyId: () => TENANT_A.id,
      onSwitched: (id) => activated.push(id),
      onRejected: (outcome) => rejected.push(outcome.code),
    });

    expect(result.ok).toBe(false);
    expect(result.code).toBe("TENANT_MISMATCH");
    expect(rejected).toEqual(["TENANT_MISMATCH"]);
    expect(activated).toEqual([]);
    expect(clearSpy).not.toHaveBeenCalled();
    expect(cacheTenants(client)).toContain(TENANT_A.id);
  });

  // SHjZNXBg (parecer 9e1bc2d, item 2): a troca estava em voo quando o logout a
  // encerrou. Não há tela de troca nem empresa anterior para reportar: propagar
  // o código cru pintaria "SESSION_CLOSED" num alerta que o usuário já deixou.
  it("(k) SESSION_CLOSED na troca em voo é recusa silenciosa: sem onRejected e sem clear", async () => {
    const client = new QueryClient();
    const clearSpy = vi.spyOn(client, "clear");
    const rejected = [];
    const activated = [];

    const result = await switchCompanyTenant({
      client,
      companyId: TENANT_B.id,
      switchTo: async () => ({ ok: false, code: "SESSION_CLOSED" }),
      onSwitched: (id) => activated.push(id),
      onRejected: (outcome) => rejected.push(outcome.code),
    });

    expect(result).toEqual({ ok: false, code: "SESSION_CLOSED" });
    expect(rejected).toEqual([]);
    expect(activated).toEqual([]);
    expect(clearSpy).not.toHaveBeenCalled();
  });

  // Controle negativo do caso (k): a recusa silenciosa vale SÓ para
  // SESSION_CLOSED. Uma empresa não permitida continua indo para o alerta.
  it("(l) COMPANY_NOT_ALLOWED depois do (k) continua acionando onRejected (não silenciou demais)", async () => {
    const client = new QueryClient();
    const rejected = [];

    const result = await switchCompanyTenant({
      client,
      companyId: TENANT_B.id,
      switchTo: async () => ({ ok: false, code: "COMPANY_NOT_ALLOWED" }),
      onRejected: (outcome) => rejected.push(outcome.code),
    });

    expect(result).toEqual({ ok: false, code: "COMPANY_NOT_ALLOWED" });
    expect(rejected).toEqual(["COMPANY_NOT_ALLOWED"]);
  });

  it("(j) seletor volta para a empresa anterior e mostra TENANT_MISMATCH quando a sessão não troca", async () => {
    const user = userEvent.setup();
    const client = new QueryClient();
    const onCompanyChanged = vi.fn();

    const controller = {
      loadCompanies: async () => [TENANT_A, TENANT_B],
      listCompanies: () => [TENANT_A, TENANT_B],
      // "Sucesso" mentiroso: o refresh devolveu a empresa antiga.
      switchTo: async () => ({ ok: true }),
    };

    render(
      <TenantSwitcher
        controller={controller}
        client={client}
        user={{ email: "marina@exemplo.test" }}
        activeCompanyId={TENANT_A.id}
        currentCompanyId={() => TENANT_A.id}
        onCompanyChanged={onCompanyChanged}
        onLogout={() => {}}
      />,
    );

    const select = await screen.findByLabelText("Trocar de empresa");
    await waitFor(() => expect(select.value).toBe(TENANT_A.id));

    await user.selectOptions(select, TENANT_B.id);

    await waitFor(() => expect(screen.getByRole("alert"))
      .toHaveTextContent("A empresa ativa não mudou. Tente novamente."));
    expect(screen.queryByText("TENANT_MISMATCH")).toBeNull();
    expect(select.value).toBe(TENANT_A.id);
    expect(onCompanyChanged).not.toHaveBeenCalled();
  });
});
