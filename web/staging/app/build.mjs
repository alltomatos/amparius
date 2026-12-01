// Build estático do client web (ADR 0050 + ADR 0052).
//
// Pipeline:
//   1. Tailwind v4 (CLI) compila src/styles.css para um intermediário FORA de
//      dist/ (node_modules/.cache/amparius-app/app.css);
//   2. esbuild gera o bundle (SPA de entrada única, que é o contrato atual do
//      prepare-preview.sh: um app-<hash>.js + app-<hash>.css + index.html);
//   3. o hash do CSS é do CSS COMPILADO, não do fonte;
//   4. gate de bundle mede cada fluxo (login/home/financeiro) e o CSS e FALHA o
//      build acima do teto (budgets.json, ADR 0052 decisão 7).
//
// Saída com hash de conteúdo, sem sourcemap (prévia pública).
import { build } from "esbuild";
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import path, { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";
import { atAliasPlugin } from "./scripts/esbuild-at-alias.mjs";
import { checkSelectCsp, EXPECTED_SELECT_STYLE_HASH } from "./scripts/select-csp.mjs";

const APP_DIR = dirname(fileURLToPath(import.meta.url));
process.chdir(APP_DIR);

const CACHE_DIR = "node_modules/.cache/amparius-app";
// Permite auditar o gate com um orçamento de prova, sem editar budgets.json:
// AMPARIUS_BUDGETS=caminho/probe.json npm run build
const BUDGETS_PATH = process.env.AMPARIUS_BUDGETS || "budgets.json";
const budgets = JSON.parse(readFileSync(BUDGETS_PATH, "utf8"));

function contentHash(buffer, size = 12) {
  return createHash("sha256").update(buffer).digest("hex").slice(0, size);
}

function kb(bytes) {
  return (bytes / 1000).toFixed(1);
}

// 1. Tailwind: fonte -> CSS compilado (fora de dist/).
const tailwindBin = resolve("node_modules/@tailwindcss/cli/dist/index.mjs");
if (!existsSync(tailwindBin)) {
  console.error("@tailwindcss/cli ausente: rode `npm ci` em web/staging/app.");
  process.exit(1);
}
mkdirSync(CACHE_DIR, { recursive: true });
rmSync("dist", { recursive: true, force: true });
mkdirSync("dist", { recursive: true });

execFileSync(
  process.execPath,
  [tailwindBin, "-i", "src/styles.css", "-o", `${CACHE_DIR}/app.css`, "--minify"],
  { stdio: "inherit" },
);

const cssBuffer = readFileSync(`${CACHE_DIR}/app.css`);
const cssGzip = gzipSync(cssBuffer).length;

// 2. Opções comuns do esbuild: bloco COMPLETO de alias + plugin @/*, JSX
//    automático sobre preact. Um bloco parcial faz o shadcn trazer
//    `lucide-react`/`react` e quebrar o build.
function esbuildOptions({ entryPoints, outdir, entryNames, write, logLevel = "silent" }) {
  return {
    entryPoints,
    bundle: true,
    splitting: true,
    format: "esm",
    outdir,
    entryNames,
    chunkNames: "[name]-[hash]",
    assetNames: "assets/[name]-[hash]",
    minify: true,
    sourcemap: false,
    jsx: "automatic",
    jsxImportSource: "preact",
    logLevel,
    metafile: true,
    write,
    alias: {
      react: "preact/compat",
      "react-dom": "preact/compat",
      "react/jsx-runtime": "preact/jsx-runtime",
      "react/jsx-dev-runtime": "preact/jsx-dev-runtime",
      "react-dom/client": "preact/compat/client",
      "react-dom/test-utils": "preact/test-utils",
      "lucide-react": "lucide-preact",
      // CSP: evita <style> em runtime de Dialog/Select (ver src/shims/).
      "react-style-singleton": resolve("src/shims/react-style-singleton.js"),
    },
    plugins: [atAliasPlugin({ rootDir: APP_DIR })],
  };
}

// 3. Bundle de produção: uma entrada (contrato do prepare-preview.sh), hash no
//    nome do entry; chunks lazy continuam hasheados pelo esbuild.
const production = await build(
  esbuildOptions({
    entryPoints: { app: "src/app.js" },
    outdir: "dist",
    entryNames: "app-[hash]",
    write: true,
    logLevel: "info",
  }),
);

const outputs = production.metafile.outputs;
const entryJs = Object.keys(outputs).find(
  (file) => outputs[file].entryPoint === "src/app.js",
);
if (!entryJs) {
  console.error("build: entry app.js não encontrado no metafile.");
  process.exit(1);
}
const appJsName = path.basename(entryJs);

// 4. CSS compilado + hash do conteúdo; o intermediário nunca fica em dist/.
const appCssName = `app-${contentHash(cssBuffer)}.css`;
writeFileSync(path.join("dist", appCssName), cssBuffer);
rmSync(CACHE_DIR, { recursive: true, force: true });

const template = readFileSync("index.html.template", "utf8");
writeFileSync(
  "index.html",
  template.replace("__APP_CSS__", appCssName).replace("__APP_JS__", appJsName),
);

// 5. Medição por fluxo com as telas ATUAIS (entradas de medição em
//    src/entries). O build mede a entrada + chunks estáticos + CSS compilado.
const flows = Object.entries(budgets.flows);
const measurement = await build(
  esbuildOptions({
    entryPoints: Object.fromEntries(flows.map(([name, flow]) => [name, flow.entry])),
    outdir: "node_modules/.cache/amparius-app/measure",
    entryNames: "[name]",
    write: false,
  }),
);

const measuredOutputs = new Map(
  measurement.outputFiles.map((file) => [path.normalize(path.resolve(APP_DIR, file.path)), file.contents]),
);
const metaOutputs = measurement.metafile.outputs;

function absKey(file) {
  return path.normalize(path.resolve(APP_DIR, file));
}

function closure(entryPath) {
  const seen = new Set();
  const walk = (current) => {
    const key = absKey(current);
    if (seen.has(key)) return;
    const out =
      metaOutputs[current] ||
      metaOutputs[current.replace(/\\/g, "/")] ||
      Object.entries(metaOutputs).find(([candidate]) => absKey(candidate) === key)?.[1];
    if (!out) return;
    seen.add(key);
    for (const imported of out.imports || []) {
      if (imported.kind === "import-statement") walk(imported.path);
    }
  };
  walk(entryPath);
  return [...seen];
}

const results = [];
let failed = false;

function gate(label, bytes, ceiling) {
  const ok = bytes <= ceiling;
  if (!ok) failed = true;
  return ok;
}

for (const [name, flow] of flows) {
  const entry = Object.keys(metaOutputs).find((key) => path.basename(key) === `${name}.js`);
  if (!entry) {
    console.error(`build: entrada de medição ${name} (${flow.entry}) não gerou saída.`);
    process.exit(1);
  }
  const files = closure(entry);
  const jsGzip = files.reduce((total, file) => {
    const contents = measuredOutputs.get(path.normalize(path.resolve(APP_DIR, file)));
    return total + (contents ? gzipSync(contents).length : 0);
  }, 0);
  const total = jsGzip + cssGzip;
  const ok = gate(name, total, flow.maxGzipBytes);
  results.push({ name, jsGzip, cssGzip, total, ceiling: flow.maxGzipBytes, ok });
}

const cssOk = gate("css", cssGzip, budgets.cssMaxGzipBytes);

// 5.1 CSP do Select: o hash do style-src é do CI/CD, mas o build confere que a
// string do pacote instalado é a mesma que o header declara.
const selectCsp = checkSelectCsp({ appDir: APP_DIR });

// 6. Relatório e gate.
console.log("\n=== bundle por fluxo (gzip, KB decimal = bytes/1000) ===");
console.log(
  "fluxo".padEnd(12) + "JS".padStart(9) + "CSS".padStart(9) + "total".padStart(9) +
    "teto".padStart(9) + "folga".padStart(9),
);
for (const result of results) {
  const margin = result.ceiling - result.total;
  console.log(
    result.name.padEnd(12) +
      kb(result.jsGzip).padStart(9) +
      kb(result.cssGzip).padStart(9) +
      kb(result.total).padStart(9) +
      kb(result.ceiling).padStart(9) +
      (margin >= 0 ? kb(margin) : `-${kb(-margin)}`).padStart(9) +
      (result.ok ? "" : "  <-- ESTOUROU"),
  );
}
console.log(
  `CSS compartilhado: ${kb(cssGzip)} KB / teto ${kb(budgets.cssMaxGzipBytes)} KB` +
    (cssOk ? "" : "  <-- ESTOUROU"),
);
console.log(`entry: ${appJsName} / ${appCssName}`);
if (selectCsp.ok) {
  console.log(`CSP Select: ${selectCsp.hash} (@radix-ui/react-select@${selectCsp.version})`);
} else {
  console.error(`CSP Select: ${selectCsp.reason || `hash divergente (${selectCsp.hash} != ${selectCsp.expected})`}`);
  failed = true;
}

writeFileSync(
  "dist/bundle-report.json",
  JSON.stringify(
    {
      budgets: BUDGETS_PATH,
      cssGzip,
      cssMaxGzipBytes: budgets.cssMaxGzipBytes,
      selectCsp: {
        ok: selectCsp.ok,
        version: selectCsp.version || null,
        hash: selectCsp.hash || null,
        expected: selectCsp.expected || EXPECTED_SELECT_STYLE_HASH,
      },
      flows: results,
    },
    null,
    2,
  ) + "\n",
);

if (failed) {
  console.error("\nGATE DE BUNDLE: build reprovado. Nenhum teto pode ser ultrapassado (ADR 0052, decisão 7).");
  process.exit(1);
}

console.log("\nGate de bundle: OK");
