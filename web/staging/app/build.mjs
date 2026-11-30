// Build estático (ADR 0050: esbuild, sem servidor Node em produção).
// `splitting: true` + `format: "esm"` é o que materializa o lazy load por
// módulo em chunks separados (um arquivo por `import()` dinâmico em
// src/modules.js), em vez de um bundle único.
import { build } from "esbuild";
import { createHash } from "node:crypto";
import { mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";

// Limpa dist: sem isso um chunk de módulo removido (ex.: vendas) continuaria
// publicado e poderia ser servido por engano.
rmSync("dist", { recursive: true, force: true });
mkdirSync("dist", { recursive: true });

function contentHash(buffer) {
  return createHash("sha256").update(buffer).digest("hex").slice(0, 8);
}

const result = await build({
  entryPoints: ["src/app.js"],
  bundle: true,
  splitting: true,
  format: "esm",
  outdir: "dist",
  minify: true,
  // Sem sourcemap: o .map nao e publicado na previa (CSP e superficie minima)
  // e o comentario //# sourceMappingURL gerava 404 no console do navegador.
  sourcemap: false,
  // Hash no entry também: sem isso app.js tinha nome fixo (diferente dos
  // chunks lazy, que o esbuild já hasheia por padrão) e um deploy novo podia
  // ser mascarado por cache/bfcache servindo o arquivo antigo sob o mesmo nome.
  entryNames: "[dir]/[name]-[hash]",
  jsxFactory: "h",
  logLevel: "info",
  metafile: true,
});

const outputPaths = Object.keys(result.metafile.outputs);
const entryJsPath = outputPaths.find(
  (p) => result.metafile.outputs[p].entryPoint === "src/app.js",
);
const appJsName = path.basename(entryJsPath);

const cssSource = readFileSync("src/styles.css");
const appCssName = `app-${contentHash(cssSource)}.css`;
writeFileSync(path.join("dist", appCssName), cssSource);

const template = readFileSync("index.html.template", "utf8");
const html = template.replace("__APP_CSS__", appCssName).replace("__APP_JS__", appJsName);
writeFileSync("index.html", html);

console.log(`entry gerado: ${appJsName} / ${appCssName}`);
console.log("chunks gerados:\n" + JSON.stringify(result.metafile.outputs, null, 2));
