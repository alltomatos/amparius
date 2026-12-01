// Plugin `@/*` do esbuild (ADR 0052, decisão 3).
//
// Por que plugin e não `alias`: o `alias` do esbuild mapeia NOME DE PACOTE, não
// prefixo arbitrário como `@/components/ui/button`. E um `onResolve` que devolve
// caminho absoluto NÃO ganha extensão: `src/components/ui/button` falharia com
// "Cannot read file". Aqui testamos as extensões explicitamente, espelhando os
// `aliases` do `components.json` e os `paths` do `jsconfig.json`.
import { existsSync } from "node:fs";
import { resolve } from "node:path";

export const AT_EXTENSIONS = [".js", ".jsx", ".mjs", ".css", "index.js", "index.jsx"];

/**
 * Resolve `@/foo` para um caminho absoluto dentro de `src/`, testando as
 * extensões na ordem fixa acima. Devolve `null` quando nada existe, para o
 * chamador decidir (o build precisa falhar, não cair num caminho inventado).
 */
export function resolveAtImport(importPath, rootDir = process.cwd()) {
  if (!importPath.startsWith("@/")) return null;
  const base = resolve(rootDir, "src", importPath.slice(2));
  for (const extension of AT_EXTENSIONS) {
    const candidate = extension.startsWith("index.")
      ? resolve(base, extension)
      : `${base}${extension}`;
    if (existsSync(candidate)) return candidate;
  }
  return null;
}

/** Plugin esbuild que usa o mesmo resolvedor do build e do teste de guarda. */
export function atAliasPlugin({ rootDir = process.cwd() } = {}) {
  return {
    name: "amparius-at-alias",
    setup(build) {
      build.onResolve({ filter: /^@\// }, (args) => {
        const found = resolveAtImport(args.path, rootDir);
        if (!found) {
          return {
            errors: [
              {
                text: `alias @/* não resolveu ${args.path} (procurado em src/ com ${AT_EXTENSIONS.join(", ")})`,
              },
            ],
          };
        }
        return { path: found };
      });
    },
  };
}
