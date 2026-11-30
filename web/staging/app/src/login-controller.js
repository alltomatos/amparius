// CW-01: fluxo de login em cima de auth-session.js, sem reescrever token,
// refresh ou armazenamento. Existe para o componente não descartar o retorno
// de `session.login` — quando o usuário tem mais de uma empresa vinculada, o
// servidor devolve `{status:"company_selection_required", companies:[...]}`
// sem sessão, e a UI precisa mostrar o seletor e reenviar com companyId
// (mesmo fluxo de web/staging/login.js).
export function createLoginFlow(session) {
  if (!session || typeof session.login !== "function") {
    throw new Error("createLoginFlow requer a sessão (auth-session.js).");
  }
  return {
    /**
     * @param {{email:string, password:string, companyId?:string}} credentials
     * @returns {Promise<{status:"company_selection_required", companies:Array}|{status:"authenticated", user:object|null}>}
     */
    async submit({ email, password, companyId }) {
      const result = await session.login(email, password, companyId);
      if (result && result.status === "company_selection_required") {
        return { status: "company_selection_required", companies: result.companies || [] };
      }
      return { status: "authenticated", user: (result && result.user) || null };
    },
  };
}
