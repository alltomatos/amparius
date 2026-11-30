// CW-01: shell visual novo sobre a sessão existente (auth-session.js) e o
// catálogo de erros (auth-catalog.js) — lógica reaproveitada sem reescrita.
import { h } from "preact";
import { useEffect, useState } from "preact/hooks";

export function Login({ ctx, catalog, onAuthenticated }) {
  const [form, setForm] = useState({ email: "", password: "", mfaCode: "" });
  const [status, setStatus] = useState("idle"); // idle | loading | error | mfa
  const [message, setMessage] = useState("");
  const [online, setOnline] = useState(typeof navigator === "undefined" ? true : navigator.onLine);

  useEffect(() => {
    function on() {
      setOnline(true);
    }
    function off() {
      setOnline(false);
    }
    window.addEventListener("online", on);
    window.addEventListener("offline", off);
    return () => {
      window.removeEventListener("online", on);
      window.removeEventListener("offline", off);
    };
  }, []);

  async function submit(e) {
    e.preventDefault();
    if (!online) return;
    setStatus("loading");
    setMessage("");
    try {
      await ctx.session.login(form.email, form.password);
      onAuthenticated();
    } catch (err) {
      const code = err && err.code;
      if (code === "MFA_REQUIRED") {
        setStatus("mfa");
        setMessage("");
      } else if (code === "MFA_INVALID") {
        setStatus("mfa");
        setMessage(catalogMessage(catalog, code));
      } else {
        setStatus("error");
        setMessage(catalogMessage(catalog, code) || "Credenciais inválidas.");
      }
    }
  }

  return h(
    "div",
    { class: "cw-login-page" },
    h(
      "form",
      { class: "cw-login-card", onSubmit: submit },
      h("div", { class: "cw-login-logo" }, "Amparius"),
      !online &&
        h(
          "div",
          { class: "cw-offline-banner", role: "status" },
          "Sem conexão. O login precisa de internet; o atendimento no balcão continua no aplicativo da loja.",
        ),
      h("label", { for: "cw-email" }, "E-mail"),
      h("input", {
        id: "cw-email",
        type: "email",
        autofocus: true,
        disabled: status === "loading",
        value: form.email,
        onInput: (e) => setForm(Object.assign({}, form, { email: e.target.value })),
      }),
      h("label", { for: "cw-password" }, "Senha"),
      h("input", {
        id: "cw-password",
        type: "password",
        disabled: status === "loading",
        value: form.password,
        onInput: (e) => setForm(Object.assign({}, form, { password: e.target.value })),
      }),
      status === "mfa" &&
        h(
          "div",
          null,
          h("label", { for: "cw-mfa" }, "Código"),
          h("input", {
            id: "cw-mfa",
            type: "text",
            value: form.mfaCode,
            onInput: (e) => setForm(Object.assign({}, form, { mfaCode: e.target.value })),
          }),
        ),
      status === "error" || (status === "mfa" && message) ? h("p", { role: "alert", class: "cw-error-text" }, message) : null,
      h(
        "button",
        { type: "submit", disabled: !online || status === "loading", class: "cw-login-submit" },
        status === "loading" ? h("span", { class: "cw-spinner", "aria-hidden": "true" }) : "Entrar",
      ),
    ),
  );
}

function catalogMessage(catalog, code) {
  if (!catalog || !code) return "";
  if (typeof catalog.messageFor === "function") return catalog.messageFor(code);
  return catalog[code] || "";
}
