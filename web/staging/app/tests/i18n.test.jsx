import { fireEvent, render, screen, waitFor } from "@testing-library/preact";
import { afterEach, expect, it, vi } from "vitest";
import { AuthenticatedApp } from "@/AuthenticatedApp";
import { Login } from "@/Login";
import { loadMessages } from "@/locales/load-app.js";
import { Language, useMessages } from "@/i18n.js";
import shell from "@/locales/shell.pt-BR.json";
import { formatCents, formatDueDate } from "@/modules/financeiro/format.js";

afterEach(() => {
  localStorage.clear();
  history.replaceState(null, "", "#/");
});

function settings(locale, putStatus = 200) {
  history.replaceState(null, "", "#/settings/navigation");
  const fetchImpl = vi.fn(async (url, init) => {
    if (String(url).endsWith("/visible-modules")) {
      return { ok: true, json: async () => ({ modules: ["finance"] }) };
    }
    if (init?.method === "PUT") {
      return { ok: putStatus === 200, status: putStatus, json: async () => JSON.parse(init.body) };
    }
    return { ok: true, json: async () => ({ navMode: "top", locale }) };
  });
  const ctx = {
    apiBase: "",
    fetchImpl,
    session: { getAccessToken: () => "test-token", currentUser: () => ({ id: "user", companyId: "tenant" }) },
  };
  render(<AuthenticatedApp ctx={ctx} />);
  return fetchImpl;
}

it("grava somente locale e atualiza Configurações e o menu sem recarregar", async () => {
  const fetchImpl = settings("pt-BR");
  const select = await screen.findByRole("combobox", { name: "Idioma" });
  await waitFor(() => expect(select).toBeEnabled());
  fireEvent.change(select, { target: { value: "es-419" } });
  expect(await screen.findByRole("heading", { name: "Navegación" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Cerrar sesión" })).toBeInTheDocument();
  expect(select).toHaveValue("es-419");
  await waitFor(() => expect(document.documentElement.lang).toBe("es-419"));
  expect(fetchImpl).toHaveBeenCalledWith("/v1/users/me/ui-preference", expect.objectContaining({
    method: "PUT",
    body: JSON.stringify({ locale: "es-419" }),
  }));
});

it.each([undefined, "en-US", "pt-PT"])("usa pt-BR quando a preferência é %s", async (value) => {
  settings(value);
  const select = await screen.findByRole("combobox", { name: "Idioma" });
  await waitFor(() => expect(select).toBeEnabled());
  expect(select).toHaveValue("pt-BR");
  expect(select.querySelector('option[value="pt-PT"]')).toBeNull();
  expect(screen.getByRole("heading", { name: "Navegação" })).toBeInTheDocument();
});

it("mantém o idioma atual quando a API recusa a gravação", async () => {
  settings("pt-BR", 403);
  const select = await screen.findByRole("combobox", { name: "Idioma" });
  await waitFor(() => expect(select).toBeEnabled());
  fireEvent.change(select, { target: { value: "es-419" } });
  expect(await screen.findByText("Não foi possível salvar o idioma. Tente novamente.")).toBeInTheDocument();
  expect(select).toHaveValue("pt-BR");
  expect(select.querySelector('option[value="pt-PT"]')).toBeNull();
  expect(select).toBeEnabled();
});

it.each(["es-419", "pt-BR"])("mantém moeda e data brasileiras com %s", async (locale) => {
  function Formatted() {
    const t = useMessages(shell);
    return <p>{t("shell.module.financeiro")} · {formatCents(123456n)} · {formatDueDate("2026-12-01")}</p>;
  }
  const messages = await loadMessages(locale);
  const { container } = render(<Language.Provider value={{ locale, messages }}><Formatted /></Language.Provider>);
  expect(container.textContent).toBe((locale === "es-419" ? "Finanzas" : "Financeiro") + " · R$\u00a01.234,56 · 01/12/2026");
});

const email = "marina@exemplo.test";

function login() {
  const onAuthenticated = vi.fn();
  const ctx = { session: { login: async () => ({ status: "authenticated" }) } };
  const view = render(<Login ctx={ctx} onAuthenticated={onAuthenticated} />);
  return { ...view, onAuthenticated };
}

it.each([true, false])("só mantém o e-mail após login bem-sucedido com Lembrar-me=%s", async (checked) => {
  const first = login();
  fireEvent.input(screen.getByLabelText("E-mail"), { target: { value: email } });
  fireEvent.input(screen.getByLabelText("Senha"), { target: { value: "teste" } });
  if (checked) fireEvent.click(screen.getByRole("checkbox", { name: "Lembrar-me" }));
  fireEvent.click(screen.getByRole("button", { name: "Entrar" }));
  await waitFor(() => expect(first.onAuthenticated).toHaveBeenCalled());
  expect(Object.values(localStorage)).toEqual(checked ? [email] : []);
  first.unmount();
  login();
  expect(screen.getByLabelText("E-mail")).toHaveValue(checked ? email : "");
  expect(screen.getByLabelText("Senha")).toHaveValue("");
});

it.each(["desmarcar", "limpar"])("%s apaga o e-mail salvo", (action) => {
  localStorage.setItem("amparius.login.remembered-email", email);
  const first = login();
  if (action === "desmarcar") fireEvent.click(screen.getByRole("checkbox", { name: "Lembrar-me" }));
  else fireEvent.input(screen.getByLabelText("E-mail"), { target: { value: "" } });
  expect(localStorage.length).toBe(0);
  first.unmount();
  login();
  expect(screen.getByLabelText("E-mail")).toHaveValue("");
});

it("mostra a negativa específica no link direto quando o módulo está oculto", async () => {
  history.replaceState(null, "", "#/m/financeiro/parcelas?id=title");
  const fetchImpl = vi.fn(async () => ({ ok: true, json: async () => ({ modules: [] }) }));
  const ctx = {
    apiBase: "", fetchImpl,
    session: { getAccessToken: () => "token", currentUser: () => ({ id: "user", companyId: "company", effectivePermissions: [] }) },
  };
  render(<AuthenticatedApp ctx={ctx} />);
  expect(await screen.findByText("Você não tem permissão para ver este título")).toBeVisible();
  expect(fetchImpl.mock.calls.every(([url]) => !url.includes("/finance/"))).toBe(true);
});
