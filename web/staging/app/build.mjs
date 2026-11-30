// Build estático (ADR 0050: esbuild, sem servidor Node em produção).
// `splitting: true` + `format: "esm"` é o que materializa o lazy load por
// módulo em chunks separados (um arquivo por `import()` dinâmico em
// src/modules.js), em vez de um bundle único.
import { build } from "esbuild";
import { cpSync, mkdirSync, rmSync } from "node:fs";

// Limpa dist: sem isso um chunk de módulo removido (ex.: vendas) continuaria
// publicado e poderia ser servido por engano.
rmSync("dist", { recursive: true, force: true });
mkdirSync("dist", { recursive: true });

await build({
  entryPoints: ["src/app.js"],
  bundle: true,
  splitting: true,
  format: "esm",
  outdir: "dist",
  minify: true,
  // Sem sourcemap: o .map nao e publicado na previa (CSP e superficie minima)
  // e o comentario //# sourceMappingURL gerava 404 no console do navegador.
  sourcemap: false,
  jsxFactory: "h",
  logLevel: "info",
  metafile: true,
}).then((result) => {
  cpSync("src/styles.css", "dist/app.css");
  const text = JSON.stringify(result.metafile.outputs, null, 2);
  console.log("chunks gerados:\n" + text);
});
