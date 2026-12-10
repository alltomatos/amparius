// #260 FIN-UI-00: a sessão restrita (companyId null) cai em Configurações >
// Empresa e não abre rota operacional, mesmo com deep link. O bloqueio real é
// do servidor (409/visible-modules vazio); aqui se prova o reflexo no shell.
import { beforeEach, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";
import AuthenticatedApp from "@/AuthenticatedApp.jsx";
import { activateHelp } from "@/help-panel.js";
import { openHelp } from "../../../control-plane/help.mjs";

vi.mock("../../../control-plane/help.mjs", async (importOriginal) => ({
  ...await importOriginal(),
  openHelp: vi.fn(),
}));

const token = "x." + btoa(JSON.stringify({ tenant_id: "tenant", sub: "user" })) + ".x";
const reply = (status, payload) => new Response(payload ? JSON.stringify(payload) : null, { status });

function controller() {
  return {
    loadCompanies: vi.fn(async () => { throw new Error("409"); }),
    listCompanies: () => [],
    switchTo: vi.fn(),
    reset: vi.fn(),
  };
}

function setup(user, modulesStatus = 200) {
  const ctx = {
    apiBase: "",
    fetchImpl: vi.fn((url) => {
      if (url.includes("/v1/users/me/visible-modules")) return reply(modulesStatus, { modules: [] });
      if (url.includes("/v1/users/me/ui-preference")) return reply(200, { navMode: "top", locale: "pt-BR" });
      if (url === "/v1/identity/company") return reply(200, { hasCompany: false });
      return reply(409, { code: "TENANT_COMPANY_NOT_REGISTERED" });
    }),
    session: {
      getAccessToken: () => token,
      currentUser: () => user,
      expire: vi.fn(),
      logout: vi.fn(async () => {}),
      setOnSessionExpired: () => () => {},
    },
  };
  render(<AuthenticatedApp ctx={ctx} switcher={controller()} userEmail="dono@exemplo.test"
    onLoggedOut={vi.fn()} onSessionExpired={vi.fn()} />);
  return ctx.fetchImpl;
}

beforeEach(() => {
  location.hash = "#/m/financeiro";
});

it("sessão restrita é presa em Configurações > Empresa e mostra o cadastro da matriz", async () => {
  setup({ id: "user", companyId: null, restricted: true, roles: ["owner"],
    effectivePermissions: ["identity.company:read", "identity.company:write"] });

  expect(await screen.findByText("Cadastro da matriz", {}, { timeout: 15000 })).toBeVisible();
  expect(location.hash).toBe("#/settings/company");
  // Menu vindo do servidor (visible-modules vazio): só Configurações, sem
  // seletor de empresa (não há empresa para escolher).
  expect(screen.getByRole("button", { name: "Configurações" })).toBeTruthy();
  expect(screen.getByRole("tab", { name: "Empresa" })).toBeTruthy();
  expect(screen.queryByLabelText("Trocar de empresa")).toBeNull();
  expect(screen.queryByText(/Não foi possível trocar de empresa/)).toBeNull();
  expect(screen.queryByRole("button", { name: "Financeiro" })).toBeNull();
}, 30000);

it("sessão com empresa não é presa: a rota operacional pedida continua", async () => {
  setup({ id: "user", companyId: "company", restricted: false, roles: ["owner"],
    effectivePermissions: ["finance:read"] });

  expect(await screen.findByRole("button", { name: "Sair" }, { timeout: 15000 })).toBeTruthy();
  expect(location.hash).toBe("#/m/financeiro");
}, 30000);

it.each([[[]], [["identity.company:write"]]])("orienta na rota obrigatória sem leitura de Empresa (%j)", async (permissions) => {
  const fetchImpl = setup({ id: "user", companyId: null, effectivePermissions: permissions }, 500);
  const heading = await screen.findByRole("heading", { name: "Empresa" }, { timeout: 15000 });
  expect(heading).toHaveFocus();
  expect(screen.getByText(/Peça a um administrador/)).toBeVisible();
  expect(screen.getByText(/Não foi possível consultar os módulos disponíveis/)).toBeVisible();
  expect(screen.queryByText("Cadastro da matriz")).toBeNull();
  const events = userEvent.setup();
  await events.tab({ shift: true });
  expect(screen.getByRole("tab", { name: "Empresa" })).toHaveFocus();
  await events.keyboard("{ArrowLeft}");
  expect(location.hash).toBe("#/settings/company");
  expect(fetchImpl.mock.calls.some(([url]) => url.startsWith("/v1/identity/compan"))).toBe(false);
}, 30000);


it("abre o guia de Empresa pelo botão e por F1 na rota obrigatória", async () => {
  setup({ id: "user", companyId: null, effectivePermissions: [] });
  const trigger = await screen.findByRole("button", { name: "Abrir ajuda desta tela" }, { timeout: 15000 });
  const rects = vi.spyOn(trigger, "getClientRects").mockReturnValue([{}]);
  vi.stubGlobal("__cwCtx", { session: { isAuthenticated: () => true } });
  try {
    activateHelp(new MouseEvent("click"), trigger);
    activateHelp({ type: "keydown", key: "F1", target: trigger });
    expect(openHelp.mock.calls.map(([options]) => options.id)).toEqual([
      "erp-configuracoes-empresa", "erp-configuracoes-empresa",
    ]);
  } finally {
    rects.mockRestore();
    vi.unstubAllGlobals();
  }
}, 30000);
