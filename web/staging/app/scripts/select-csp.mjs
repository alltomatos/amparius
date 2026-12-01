// CSP do Select (ADR 0052, decisão 4/8 — bloqueio da fatia 2).
//
// O @radix-ui/react-select injeta uma <style> em runtime com o CSS do viewport
// (esconde a scrollbar). Com `style-src 'self'` sem 'unsafe-inline' essa tag é
// bloqueada, a menos que o header da borda carregue o sha256 da string exata.
// O header é do CI/CD (Caddyfile) — este módulo só MEDE e FALHA o build quando
// a string do pacote instalado diverge do hash combinado, para o Caddy nunca
// ficar com um hash velho em silêncio.
import { createHash } from "node:crypto";
import { existsSync, readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

export const SELECT_CSP_PACKAGE = "@radix-ui/react-select";
// Hash combinado com o CI/CD. Mudou o pacote -> o build falha e pede o novo
// header; nunca se atualiza o Caddyfile a partir daqui.
export const EXPECTED_SELECT_STYLE_HASH = "sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=";

export function extractSelectViewportCss(source) {
  const match = source.match(/__html:\s*`(\[data-radix-select-viewport\][^`]*)`/);
  return match ? match[1] : null;
}

export function sha256Hash(text) {
  return "sha256-" + createHash("sha256").update(text, "utf8").digest("base64");
}

export function checkSelectCsp({ appDir = resolve(dirname(fileURLToPath(import.meta.url)), "..") } = {}) {
  const packageDir = join(appDir, "node_modules", ...SELECT_CSP_PACKAGE.split("/"));
  const manifestPath = join(packageDir, "package.json");
  if (!existsSync(manifestPath)) {
    return {
      ok: false,
      reason: `${SELECT_CSP_PACKAGE} não está instalado (rode npm ci em web/staging/app).`,
    };
  }
  const manifest = JSON.parse(readFileSync(manifestPath, "utf8"));
  const entry = manifest.module || manifest.main || "dist/index.mjs";
  const source = readFileSync(join(packageDir, entry), "utf8");
  const css = extractSelectViewportCss(source);
  if (!css) {
    return {
      ok: false,
      version: manifest.version,
      reason: `não achei a string [data-radix-select-viewport] em ${SELECT_CSP_PACKAGE}@${manifest.version} (${entry}).`,
    };
  }
  const hash = sha256Hash(css);
  return {
    ok: hash === EXPECTED_SELECT_STYLE_HASH,
    version: manifest.version,
    entry,
    css,
    hash,
    expected: EXPECTED_SELECT_STYLE_HASH,
  };
}
