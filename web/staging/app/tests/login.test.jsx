// CW-01 — critérios de aceite da §3 (docs/design/ux-navegacao-modulos-client-web.md).
//
// Cobre o que a reescrita promete: foco em idle, type/autocomplete dos campos,
// MFA sem perder credenciais, mensagem genérica que não enumera usuário,
// offline com banner e botão desabilitado, e o fluxo de seleção de empresa.
import { beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";

import { Login } from "@/Login";
import { Language } from "@/i18n";

const CATALOG = {
  errorMessage(code) {
    const messages = {
      VALIDATION_ERROR: "Verifique os campos e tente novamente.",
      TOTP_INVALID: "Código incorreto. Verifique o horário do seu dispositivo e tente de novo.",
      ACCOUNT_LOCKED: "Conta temporariamente bloqueada por tentativas incorretas.",
    };
    return messages[code] || `errors.AUTH.${code}`;
  },
};

function setup(loginImpl) {
  const session = { login: vi.fn(loginImpl) };
  const onAuthenticated = vi.fn();
  const view = render(
    <Login ctx={{ session }} catalog={CATALOG} onAuthenticated={onAuthenticated} />,
  );
  return { session, onAuthenticated, ...view };
}

function rejection(code) {
  const error = new Error(code);
  error.code = code;
  return Promise.reject(error);
}

beforeEach(() => {
  Object.defineProperty(navigator, "onLine", { configurable: true, value: true });
});

describe("CW-01 login", () => {
  it("idle: foco no e-mail e campos com type/autocomplete corretos", async () => {
    const { container } = setup(async () => ({ status: "authenticated", user: null }));

    expect(container.querySelector('[data-slot="card-footer"]')).toHaveClass("justify-center");
    expect(container.querySelector('[data-slot="card"]')).toHaveClass("shadow-xl");

    const email = screen.getByLabelText("E-mail");
    await waitFor(() => expect(email).toHaveFocus());
    expect(email).toHaveAttribute("type", "email");
    expect(email).toHaveAttribute("autocomplete", "email");

    const password = screen.getByLabelText("Senha");
    expect(password).toHaveAttribute("type", "password");
    expect(password).toHaveAttribute("autocomplete", "current-password");
  });

  it("critério 1: e-mail/senha válidos autenticam sem pedir MFA", async () => {
    const user = userEvent.setup();
    const { session, onAuthenticated } = setup(async () => ({ status: "authenticated", user: null }));

    await user.type(screen.getByLabelText("E-mail"), "marina@exemplo.test");
    await user.type(screen.getByLabelText("Senha"), "segredo");
    await user.click(screen.getByRole("button", { name: "Entrar" }));

    await waitFor(() => expect(onAuthenticated).toHaveBeenCalledWith("marina@exemplo.test"));
    expect(screen.queryByLabelText("Código de verificação")).toBeNull();
    expect(session.login).toHaveBeenCalledWith("marina@exemplo.test", "segredo", undefined);
  });

  it("critério 2: MFA_REQUIRED abre o código sem perder e-mail/senha, mas não envia OTP", async () => {
    const user = userEvent.setup();
    const { session } = setup(async () => rejection("MFA_REQUIRED"));

    const email = screen.getByLabelText("E-mail");
    const password = screen.getByLabelText("Senha");
    await user.type(email, "marina@exemplo.test");
    await user.type(password, "segredo");
    await user.click(screen.getByRole("button", { name: "Entrar" }));

    const code = await screen.findByLabelText("Código de verificação");
    expect(code).toHaveAttribute("autocomplete", "one-time-code");
    expect(code).toHaveAttribute("inputmode", "numeric");
    expect(email).toHaveValue("marina@exemplo.test");
    expect(password).toHaveValue("segredo");
    expect(screen.getByRole("button", { name: "Verificar e entrar" })).toBeInTheDocument();
  });

  it("guarda de MFA: com verificação pendente, submeter não chama o login de novo", async () => {
    const user = userEvent.setup();
    const { session, container } = setup(async () => rejection("MFA_REQUIRED"));

    await user.type(screen.getByLabelText("E-mail"), "marina@exemplo.test");
    await user.type(screen.getByLabelText("Senha"), "segredo");
    await user.click(screen.getByRole("button", { name: "Entrar" }));

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Verificação em duas etapas ainda não habilitada");

    const submit = screen.getByRole("button", { name: "Verificar e entrar" });
    expect(submit).toBeDisabled();
    expect(screen.getByLabelText("Código de verificação")).toBeDisabled();

    // Mesmo forçando o submit do formulário, o fluxo não é chamado de novo:
    // o contrato v1 não tem campo de OTP e nada é inventado no payload.
    container.querySelector("form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await new Promise((resolve) => setTimeout(resolve, 10));
    expect(session.login).toHaveBeenCalledTimes(1);
  });

  it("critério 3: três recusas mostram a MESMA mensagem genérica (anti-enumeração)", async () => {
    const user = userEvent.setup();
    let call = 0;
    const { session } = setup(async () => {
      call += 1;
      return rejection(["INVALID_CREDENTIALS", "USER_NOT_FOUND", "INVALID_PASSWORD"][call - 1]);
    });

    const email = screen.getByLabelText("E-mail");
    const password = screen.getByLabelText("Senha");
    await user.type(email, "marina@exemplo.test");

    const texts = [];
    for (let attempt = 0; attempt < 3; attempt++) {
      await user.type(password, "errada");
      await user.click(screen.getByRole("button", { name: "Entrar" }));
      const alert = await screen.findByRole("alert");
      texts.push(alert.querySelector("p").textContent);
      expect(alert.textContent).not.toMatch(/marina|não existe|desconhecid/i);
    }

    expect(session.login).toHaveBeenCalledTimes(3);
    expect(new Set(texts).size).toBe(1);
    expect(texts[0]).toBe("E-mail ou senha incorretos.");
  });

  it("critério 4: offline mostra banner e desabilita; reconectar reabilita", async () => {
    const user = userEvent.setup();
    Object.defineProperty(navigator, "onLine", { configurable: true, value: false });
    setup(async () => ({ status: "authenticated", user: null }));

    expect(await screen.findByRole("status")).toHaveTextContent("Sem conexão");
    const submit = screen.getByRole("button", { name: "Entrar" });
    expect(submit).toBeDisabled();

    Object.defineProperty(navigator, "onLine", { configurable: true, value: true });
    window.dispatchEvent(new Event("online"));

    await waitFor(() => expect(screen.queryByRole("status")).toBeNull());
    expect(submit).toBeEnabled();
    expect(user).toBeTruthy();
  });

  it("sessão expirada: aviso na tela e e-mail da sessão no campo, sem gravar storage", async () => {
    localStorage.clear();
    render(
      <Login
        ctx={{ session: { login: vi.fn() } }}
        catalog={CATALOG}
        onAuthenticated={() => {}}
        initialEmail="marina@exemplo.test"
        sessionExpired
      />,
    );

    expect(await screen.findByRole("status")).toHaveTextContent("Sessão expirada. Entre novamente.");
    expect(screen.getByLabelText("E-mail")).toHaveValue("marina@exemplo.test");
    // O e-mail veio do estado da sessão, não de um novo registro local.
    expect(localStorage.getItem("amparius.login.remembered-email")).toBeNull();
  });

  it("gntFjdb1: a faixa de sessão expirada some quando o login seguinte falha", async () => {
    const user = userEvent.setup();
    render(
      <Login
        ctx={{ session: { login: vi.fn(() => Promise.reject(Object.assign(new Error("401"), { status: 401 }))) } }}
        catalog={CATALOG}
        onAuthenticated={() => {}}
        initialEmail="marina@exemplo.test"
        sessionExpired
      />,
    );
    expect(await screen.findByRole("status")).toHaveTextContent("Sessão expirada. Entre novamente.");
    await user.type(screen.getByLabelText("Senha"), "senha-errada");
    await user.click(screen.getByRole("button", { name: "Entrar" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("E-mail ou senha incorretos.");
    expect(screen.queryByText("Sessão expirada. Entre novamente.")).toBeNull();
  });

  it("gntFjdb1: a faixa some já no envio pendente", async () => {
    const user = userEvent.setup();
    let rejectLogin;
    const login = vi.fn(() => new Promise((_, reject) => { rejectLogin = reject; }));
    render(
      <Login
        ctx={{ session: { login } }}
        catalog={CATALOG}
        onAuthenticated={() => {}}
        initialEmail="marina@exemplo.test"
        sessionExpired
      />,
    );
    expect(await screen.findByRole("status")).toHaveTextContent("Sessão expirada. Entre novamente.");
    await user.type(screen.getByLabelText("Senha"), "senha");
    await user.click(screen.getByRole("button", { name: "Entrar" }));
    // Antes da resposta: a faixa não está mais na tela.
    expect(screen.queryByText("Sessão expirada. Entre novamente.")).toBeNull();
    rejectLogin(Object.assign(new Error("401"), { status: 401 }));
    expect(await screen.findByRole("alert")).toHaveTextContent("E-mail ou senha incorretos.");
  });

  it("D745hd8w: a faixa de sessão expirada usa o catálogo do idioma ativo", async () => {
    Object.defineProperty(navigator, "language", { configurable: true, value: "pt-BR" });
    render(
      <Language.Provider value={{ locale: "es-419", messages: {} }}>
        <Login
          ctx={{ session: { login: vi.fn() } }}
          catalog={CATALOG}
          onAuthenticated={() => {}}
          initialEmail="marina@exemplo.test"
          sessionExpired
        />
      </Language.Provider>,
    );
    expect(await screen.findByRole("status")).toHaveTextContent("La sesión expiró. Ingrese nuevamente.");
    expect(screen.queryByText("Sessão expirada. Entre novamente.")).toBeNull();
  });

  it("empresa: company_selection_required abre o seletor e reenvia com companyId", async () => {
    const user = userEvent.setup();
    const { session } = setup(async (email, password, companyId) => {
      if (!companyId) {
        return {
          status: "company_selection_required",
          companies: [
            { id: "empresa-a", legalName: "Memorial Vale" },
            { id: "empresa-b", legalName: "Horizonte" },
          ],
        };
      }
      return { status: "authenticated", user: null };
    });

    await user.type(screen.getByLabelText("E-mail"), "marina@exemplo.test");
    await user.type(screen.getByLabelText("Senha"), "segredo");
    await user.click(screen.getByRole("button", { name: "Entrar" }));

    const select = await screen.findByLabelText("Empresa");
    await user.selectOptions(select, "empresa-b");
    await user.click(screen.getByRole("button", { name: "Entrar na empresa" }));

    await waitFor(() =>
      expect(session.login).toHaveBeenLastCalledWith("marina@exemplo.test", "segredo", "empresa-b"),
    );
  });
});
