const key = "amparius.login.remembered-email";

export function readRememberedEmail() {
  try {
    return localStorage.getItem(key) ?? "";
  } catch {
    return "";
  }
}

export function rememberEmail(email) {
  try {
    if (email) localStorage.setItem(key, email);
    else localStorage.removeItem(key);
  } catch {
    // O navegador pode bloquear armazenamento. A autenticação segue normalmente.
  }
}
