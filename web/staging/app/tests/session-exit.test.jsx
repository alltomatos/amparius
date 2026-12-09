// Encerramento unificado da sessão no client web (cartões V63XI50g e EoXkf3VN).
//
// Usa a sessão REAL de web/staging/auth-session.js (script clássico carregado
// pela página, como no navegador) e o controlador REAL do seletor de empresa
// (company-switch.js). Só o transporte HTTP é falso.
//
// Cobertura aqui: (a) 401 em authorizedFetch encerra uma única vez, limpa
// tokens/storage/cache/lista e avisa o App; (b) troca em voo não reaplica o
// token tardio depois da expiração (epoch); (c) EoXkf3VN: falha da limpeza do
// cache ainda reseta o seletor e conclui o encerramento; (e) Sair normal.
// O caso (d) do P3 (SESSION_CLOSED x REFRESH_INVALID) fica em
// web/staging/auth-session.test.mjs, onde o relógio/epoch são determinísticos.
import { beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";
import "../../auth-session.js";
import "../../company-switch.js";
import { AuthenticatedApp } from "@/AuthenticatedApp";
import { getQueryClient, resetQueryClientForTests } from "@/tenant/query";

beforeEach(resetQueryClientForTests);

const COMPANY_A = { id: "company-a", legalName: "Empresa A" };
const COMPANY_B = { id: "company-b", legalName: "Empresa B" };

// sessionStorage falso: o refreshToken da sessão real só pode viver aqui.
function fakeStorage() {
  const data = new Map();
  return {
    getItem: (key) => (data.has(key) ? data.get(key) : null),
    setItem: (key, value) => data.set(key, value),
    removeItem: (key) => data.delete(key),
  };
}

function realSession({ refresh } = {}) {
  const storage = fakeStorage();
  const logoutCalls = [];
  const clientAPI = {
    login: async () => ({
      accessToken: "access-1",
      accessTokenExpiresIn: 600,
      refreshToken: "refresh-1",
      user: { id: "u-1", companyId: COMPANY_A.id, email: "marina@exemplo.test" },
    }),
    refresh: refresh || (async () => {
      throw Object.assign(new Error("refresh não esperado"), { code: "REFRESH_INVALID" });
    }),
    logout: async (...args) => {
      logoutCalls.push(args);
      return {};
    },
  };
  const session = window.AmpariusAuthSession.createAuthSession({ clientAPI, storage, now: () => 0 });
  return { session, storage, logoutCalls };
}

function context(session, { status = 200 } = {}) {
  const requests = [];
  return {
    requests,
    apiBase: "",
    fetchImpl: async (url) => {
      requests.push(String(url));
      if (status !== 200) return { ok: false, status };
      if (String(url).includes("/v1/users/me/visible-modules")) {
        return { ok: true, status: 200, json: async () => ({ modules: [] }) };
      }
      return { ok: true, status: 200, json: async () => ({ navMode: "top", locale: "pt-BR" }) };
    },
    session,
  };
}

function switcherFor(session) {
  return window.AmpariusCompanySwitch.createCompanySwitch({
    session,
    clientAPI: { listCompanies: async () => ({ items: [COMPANY_A] }) },
  });
}

// Monta o shell autenticado com a sessão real já logada e um cache da sessão.
async function setup({ status = 200, refresh } = {}) {
  const { session, storage, logoutCalls } = realSession({ refresh });
  await session.login("marina@exemplo.test", "senha");
  const ctx = context(session, { status });
  const switcher = switcherFor(session);
  const client = getQueryClient();
  client.setQueryData(["finance", "titles", COMPANY_A.id, "u-1"], { items: [1] });

  const order = [];
  const realReset = switcher.reset;
  const resetSpy = vi.spyOn(switcher, "reset").mockImplementation(() => {
    order.push("reset");
    realReset();
  });
  const onLoggedOut = vi.fn(() => order.push("logged-out"));
  const onSessionExpired = vi.fn(() => order.push("expired"));

  render(
    <AuthenticatedApp
      ctx={ctx}
      switcher={switcher}
      userEmail="marina@exemplo.test"
      onLoggedOut={onLoggedOut}
      onSessionExpired={onSessionExpired}
    />,
  );
  return { session, storage, ctx, switcher, client, order, resetSpy, onLoggedOut, onSessionExpired, logoutCalls };
}

it("(a) 401 na leitura de módulos encerra a sessão uma vez, limpa cache e lista, e avisa o App", async () => {
  const { session, storage, switcher, client, order, onLoggedOut, onSessionExpired, logoutCalls } =
    await setup({ status: 401 });

  await waitFor(() => expect(onSessionExpired).toHaveBeenCalledTimes(1));

  // Duas leituras em paralelo respondem 401 (módulos e preferência): a segunda
  // já encontra a sessão encerrada e não notifica de novo.
  expect(onLoggedOut).not.toHaveBeenCalled();
  expect(session.getAccessToken()).toBeNull();
  expect(storage.getItem("amparius.auth.refreshToken")).toBeNull();
  expect(session.isAuthenticated()).toBe(false);
  expect(client.getQueryCache().getAll()).toEqual([]);
  expect(switcher.listCompanies()).toEqual([]);
  // O encerramento local acontece antes de avisar o App (o login já pode
  // aparecer, sem dado da empresa anterior).
  expect(order).toEqual(["reset", "expired"]);
  // /v1/auth/logout é best-effort: não é aguardado para encerrar a sessão local.
  await waitFor(() => expect(logoutCalls).toHaveLength(1));
});

it("(b) troca em voo resolvida depois da expiração não reaplica o token tardio (epoch)", async () => {
  let releaseSwitch;
  const gate = new Promise((resolve) => {
    releaseSwitch = resolve;
  });
  const { session, onSessionExpired } = await setup({
    status: 200,
    refresh: async () => {
      await gate;
      return {
        accessToken: "access-2",
        accessTokenExpiresIn: 600,
        refreshToken: "refresh-2",
        user: { id: "u-1", companyId: COMPANY_B.id },
      };
    },
  });

  const switching = session.switchCompany(COMPANY_B.id); // refresh preso no gate
  expect(session.expire("UNAUTHORIZED")).toBe(true); // 401 chega antes da troca
  releaseSwitch(); // só agora o refresh da troca responde

  await expect(switching).rejects.toMatchObject({ code: "SESSION_CLOSED" });
  await waitFor(() => expect(onSessionExpired).toHaveBeenCalledTimes(1));

  expect(session.getAccessToken()).toBeNull();
  expect(session.currentUser()).toBeNull();
  expect(session.isAuthenticated()).toBe(false);
});

it("(c) EoXkf3VN: falha ao limpar o cache ainda reseta o seletor e conclui o logout", async () => {
  const user = userEvent.setup();
  const { session, switcher, client, order, onLoggedOut, onSessionExpired, logoutCalls } =
    await setup({ status: 200 });
  // A limpeza do cache falha: o encerramento local não pode parar por isso.
  client.cancelQueries = () => {
    throw new Error("cache indisponível");
  };

  await user.click(await screen.findByRole("button", { name: "Sair" }));

  await waitFor(() => expect(onLoggedOut).toHaveBeenCalledTimes(1));
  expect(onSessionExpired).not.toHaveBeenCalled();
  expect(switcher.reset).toHaveBeenCalled();
  expect(switcher.listCompanies()).toEqual([]);
  expect(order).toEqual(["reset", "logged-out"]);
  expect(session.getAccessToken()).toBeNull();
  expect(logoutCalls).toHaveLength(1);
});

it("(e) Sair normal limpa a sessão e chama onLoggedOut uma única vez (clique duplo no mesmo tick)", async () => {
  const { session, switcher, client, onLoggedOut, onSessionExpired, logoutCalls } = await setup();

  const button = await screen.findByRole("button", { name: "Sair" });
  // Dois cliques no mesmo tick: o segundo entra com o encerramento em curso e
  // não pode duplicar logout/aviso.
  fireEvent.click(button);
  fireEvent.click(button);

  await waitFor(() => expect(onLoggedOut).toHaveBeenCalledTimes(1));
  expect(onSessionExpired).not.toHaveBeenCalled();
  expect(client.getQueryCache().getAll()).toEqual([]);
  expect(switcher.listCompanies()).toEqual([]);
  expect(session.getAccessToken()).toBeNull();
  expect(logoutCalls).toHaveLength(1);
});

it("(f) desmontar o shell remove o handler de expiração (cleanup)", async () => {
  const { session, onSessionExpired } = await setup();

  cleanup(); // componente desmontado: o efeito devolve o cancelamento

  // A sessão expira depois do desmonte: o encerramento local acontece, mas o
  // handler que ficou registrado no auth-session não pode mais avisar a tela.
  expect(session.expire("UNAUTHORIZED")).toBe(true);
  expect(session.getAccessToken()).toBeNull();
  // A notificação do handler é assíncrona (endSession espera a limpeza): espera
  // o tick para não passar por engano antes de ela acontecer.
  await new Promise((resolve) => setTimeout(resolve, 20));
  expect(onSessionExpired).not.toHaveBeenCalled();
});
