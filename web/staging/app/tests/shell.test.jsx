// Shell autenticado (chunk carregado por import() após o login).
//
// Prova que ele renderiza sozinho, com a sessão injetada, que a grade mostra
// SOMENTE os módulos devolvidos por visible-modules e que a preferência de
// navegação vem do servidor (top × sidebar) — sem depender do backend.
import { describe, expect, it } from "vitest";
import { render, screen, waitFor } from "@testing-library/preact";

import { AuthenticatedApp, parseRoute } from "@/AuthenticatedApp";

function fakeCtx(modules, { navMode = "top", navOk = true } = {}) {
  const calls = [];
  return {
    calls,
    apiBase: "",
    fetchImpl: async (url) => {
      const path = String(url);
      calls.push(path);
      if (path.includes("/v1/users/me/visible-modules")) {
        return { ok: true, status: 200, json: async () => ({ modules }) };
      }
      if (path.includes("/v1/users/me/ui-preference")) {
        return navOk
          ? { ok: true, status: 200, json: async () => ({ navMode }) }
          : { ok: false, status: 500 };
      }
      return { ok: false, status: 404, json: async () => ({}) };
    },
    session: {
      getAccessToken: () => "token",
      currentUser: () => ({ companyId: "tenant-a" }),
      logout: async () => {},
    },
  };
}

describe("shell autenticado", () => {
  it("parseRoute reconhece home, módulo, aba e configurações", () => {
    expect(parseRoute("#/home")).toEqual({ name: "home" });
    expect(parseRoute("#/m/financeiro")).toEqual({ name: "module", moduleId: "financeiro", tab: undefined });
    expect(parseRoute("#/m/financeiro/titulos")).toEqual({
      name: "module",
      moduleId: "financeiro",
      tab: "titulos",
    });
    expect(parseRoute("#/settings/navigation")).toEqual({ name: "settings" });
    expect(parseRoute("#/desconhecido")).toEqual({ name: "home" });
  });

  it("renderiza a grade apenas com o que o servidor liberou, e o usuário no shell", async () => {
    render(
      <AuthenticatedApp
        ctx={fakeCtx(["finance"])}
        switcher={null}
        userEmail="marina@exemplo.test"
        onLoggedOut={() => {}}
      />,
    );

    expect(await screen.findByText("marina@exemplo.test")).toBeInTheDocument();

    // A barra e a grade usam o mesmo mapa; basta que exista ao menos um botão.
    expect((await screen.findAllByRole("button", { name: "Financeiro" })).length).toBeGreaterThan(0);
    expect(screen.queryAllByRole("button", { name: "Funerário" })).toHaveLength(0);
    expect(screen.queryAllByRole("button", { name: "Cadastros" })).toHaveLength(0);
    expect(screen.getAllByRole("button", { name: "Configurações" }).length).toBeGreaterThan(0);
    expect(screen.getByRole("button", { name: "Sair" })).toBeInTheDocument();
  });

  it("preferência do servidor escolhe a navegação: sidebar vira coluna fixa", async () => {
    render(
      <AuthenticatedApp
        ctx={fakeCtx(["finance"], { navMode: "sidebar" })}
        switcher={null}
        userEmail="marina@exemplo.test"
        onLoggedOut={() => {}}
      />,
    );

    await waitFor(() => expect(document.querySelector("aside")).not.toBeNull());
    // A coluna fixa (≥1024 px) é vertical; o cabeçalho compacto (<1024 px)
    // mantém a faixa horizontal (CW-06).
    const aside = document.querySelector("aside");
    const sidebarNav = aside.querySelector('[aria-label="Módulos"]');
    expect(sidebarNav.className).toContain("flex-col");
    expect(sidebarNav.querySelector('[aria-current="page"]')).toBeNull();
  });

  it("falha ao ler a preferência não bloqueia a home", async () => {
    render(
      <AuthenticatedApp
        ctx={fakeCtx(["finance"], { navOk: false })}
        switcher={null}
        userEmail="marina@exemplo.test"
        onLoggedOut={() => {}}
      />,
    );

    expect(await screen.findByRole("heading", { name: "Módulos disponíveis" })).toBeInTheDocument();
    // Sem preferência confirmada, o padrão visual é a barra no topo.
    expect(document.querySelector("aside")).toBeNull();
    expect(screen.getByRole("navigation", { name: "Módulos" })).toBeInTheDocument();
  });
});
