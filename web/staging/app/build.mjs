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
import { existsSync, mkdirSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import path, { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";
import { atAliasPlugin } from "./scripts/esbuild-at-alias.mjs";
import { generate, readInputs } from "../../../scripts/help/build.mjs";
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
const catalog = generate(readInputs());
const catalogHash = contentHash(catalog.get("manifest.sha256"));
const catalogDirectory = `dist/help-${catalogHash}`;
mkdirSync(catalogDirectory, { recursive: true });
for (const [file, content] of catalog) {
  if (file.startsWith("pages/") && !JSON.parse(content).retired) {
    writeFileSync(path.join(catalogDirectory, path.basename(file)), content);
  }
}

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
    define: { HELP_CATALOG_HASH: JSON.stringify(catalogHash) },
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

// 5. Medição por fluxo.
//
// Dois tipos de fluxo (budgets.json, campo `source`):
//   - "production": medido na SAÍDA DE PRODUÇÃO, que é a entrada publicada de
//     verdade. `app` é o que o usuário deslogado baixa; `home-app` é a MESMA
//     entrada mais os chunks que o shell autenticado importa por import(),
//     porque é isso que o usuário baixa depois do login (P1.1 do Analista:
//     o fluxo antigo `home` media src/entries/home.js, que não é publicado).
//   - "measure" (padrão): entrada de medição em src/entries, para um chunk que
//     não tem entrada própria (Financeiro).
// Cada fluxo é medido SÓ em JS (decisão 7, revisão 4). O CSS é um arquivo
// único com teto próprio: somá-lo em cada fluxo contava o mesmo download duas
// vezes e escondia qual dos dois estourou.
const flows = Object.entries(budgets.flows);

function absKey(file) {
  return path.normalize(path.resolve(APP_DIR, file));
}

const productionBytes = new Map();
for (const [file, output] of Object.entries(production.metafile.outputs)) {
  if (!file.endsWith(".js")) continue;
  productionBytes.set(absKey(file), gzipSync(readFileSync(file)).length);
}

function findEntryOutput(metaOutputs, entryPoint) {
  return Object.keys(metaOutputs).find((key) => metaOutputs[key].entryPoint === entryPoint);
}

function closure(metaOutputs, entryPath, { includeDynamic = false } = {}) {
  const seen = new Set();
  // `allowDynamic` só vale na entrada: mede o shell autenticado que a entrada
  // baixa por import(), mas NÃO segue os import() do shell (os módulos), que
  // são fluxos próprios.
  const walk = (current, allowDynamic) => {
    const key = absKey(current);
    if (seen.has(key)) return;
    const out =
      metaOutputs[current] ||
      metaOutputs[current.replace(/\\/g, "/")] ||
      Object.entries(metaOutputs).find(([candidate]) => absKey(candidate) === key)?.[1];
    if (!out) return;
    seen.add(key);
    for (const imported of out.imports || []) {
      if (imported.kind === "import-statement") walk(imported.path, allowDynamic);
      else if (allowDynamic && imported.kind === "dynamic-import") {
        // Ajuda só baixa após interação ou deep link, fora da abertura da home.
        const helpEntry = findEntryOutput(metaOutputs, "src/help-panel.js");
        const activationEntry = findEntryOutput(metaOutputs, "src/Activation.jsx");
        const separateFlows = [helpEntry, activationEntry].filter(Boolean).map(absKey);
        if (!separateFlows.includes(absKey(imported.path))) walk(imported.path, false);
      }
    }
  };
  walk(entryPath, includeDynamic);
  return [...seen];
}

// Antecipe apenas o grafo estático do login. Ativação, ajuda e shell
// autenticado continuam sob demanda.
const loginPreloads = closure(outputs, entryJs).map((file) => "./dist/" + path.basename(file));
const template = readFileSync("index.html.template", "utf8");
const html = template
  .replace("__APP_CSS__", appCssName)
  .replace("__APP_JS__", appJsName)
  .replace("__APP_PRELOADS__", loginPreloads.map((href) =>
    `  <link rel="modulepreload" href="${href}" />`).join("\n"));
const preloaded = new Set(Array.from(html.matchAll(/<link rel="modulepreload" href="([^"]+)"/g), ([, href]) => href));
for (const href of loginPreloads) {
  if (!preloaded.has(href)) throw new Error(`modulepreload ausente no login: ${href}`);
}
writeFileSync("index.html", html);

const measurementFlows = flows.filter(([, flow]) => flow.source !== "production");
let measurement = null;
let measuredOutputs = new Map();
if (measurementFlows.length) {
  measurement = await build(
    esbuildOptions({
      entryPoints: Object.fromEntries(measurementFlows.map(([name, flow]) => [name, flow.entry])),
      outdir: "node_modules/.cache/amparius-app/measure",
      entryNames: "[name]",
      write: false,
    }),
  );
  measuredOutputs = new Map(
    measurement.outputFiles.map((file) => [path.normalize(path.resolve(APP_DIR, file.path)), file.contents]),
  );
}

const results = [];
let failed = false;

function gate(label, bytes, ceiling) {
  const ok = bytes <= ceiling;
  if (!ok) failed = true;
  return ok;
}

for (const [name, flow] of flows) {
  const fromProduction = flow.source === "production";
  const metaOutputs = fromProduction ? production.metafile.outputs : measurement.metafile.outputs;
  const entry = findEntryOutput(metaOutputs, flow.entry);
  if (!entry) {
    console.error(`build: fluxo ${name} (${flow.entry}) não gerou saída na medição.`);
    process.exit(1);
  }
  let files = closure(metaOutputs, entry, { includeDynamic: !!flow.includeDynamic });
  if (flow.incrementalFrom) {
    const baseEntry = findEntryOutput(metaOutputs, flow.incrementalFrom);
    if (!baseEntry) throw new Error(`build: fluxo base de ${name} não encontrado: ${flow.incrementalFrom}`);
    const baseFiles = new Set(closure(metaOutputs, baseEntry));
    if (baseFiles.has(absKey(entry))) throw new Error(`build: ${name} entrou no grafo estático do fluxo base`);
    files = files.filter((file) => !baseFiles.has(file));
  }
  if (flow.withAppEntry) {
    const shared = new Set(files.map(absKey));
    for (const file of closure(metaOutputs, entryJs)) {
      if (!shared.has(absKey(file))) files.push(file);
    }
  }
  // Guarda do fluxo pós-login: se o shell autenticado voltar a ser estático em
  // app.js, a medição "home-app" não pode medir um arquivo só e fingir folga.
  if (flow.includeDynamic && files.length < 2) {
    console.error(
      `build: fluxo ${name} inclui import() mas a closure tem ${files.length} arquivo(s); ` +
        "a entrada publicada provavelmente voltou a carregar o shell autenticado de forma estática.",
    );
    process.exit(1);
  }
  const jsGzip = files.reduce((total, file) => {
    if (fromProduction) return total + (productionBytes.get(absKey(file)) || 0);
    const contents = measuredOutputs.get(absKey(file));
    return total + (contents ? gzipSync(contents).length : 0);
  }, 0);
  const ceiling = flow.maxJsGzipBytes;
  if (!Number.isInteger(ceiling) || ceiling <= 0) {
    console.error(`build: fluxo ${name} sem maxJsGzipBytes válido em budgets.json.`);
    process.exit(1);
  }
  const ok = gate(name, jsGzip, ceiling);
  results.push({
    name,
    jsGzip,
    ceiling,
    margin: ceiling - jsGzip,
    ok,
    files: files.length,
    source: flow.source || "measure",
  });
}

const cssOk = gate("css", cssGzip, budgets.cssMaxGzipBytes);
// Um único CSS publicado (decisão 7, revisão 4): um CSS de módulo escaparia
// dos dois tetos (o do fluxo e o do CSS compartilhado) e passaria sem medição.
const distCss = readdirSync("dist").filter((file) => file.endsWith(".css"));
const singleCss = distCss.length === 1;
if (!singleCss) {
  failed = true;
  console.error(
    `build: dist/ tem ${distCss.length} arquivo(s) .css (${distCss.join(", ") || "nenhum"}); ` +
      "o contrato de prévia e o gate assumem um único CSS compartilhado.",
  );
}

// 5.1 CSP do Select: o hash do style-src é do CI/CD, mas o build confere que a
// string do pacote instalado é a mesma que o header declara.
const selectCsp = checkSelectCsp({ appDir: APP_DIR });

// 6. Relatório e gate.
console.log("\n=== bundle por fluxo (gzip, KB decimal = bytes/1000) ===");
console.log("fluxo".padEnd(12) + "JS".padStart(9) + "teto".padStart(9) + "folga".padStart(9));
for (const result of results) {
  console.log(
    result.name.padEnd(12) +
      kb(result.jsGzip).padStart(9) +
      kb(result.ceiling).padStart(9) +
      (result.margin >= 0 ? kb(result.margin) : `-${kb(-result.margin)}`).padStart(9) +
      (result.ok ? "" : "  <-- ESTOUROU"),
  );
}
const cssMargin = budgets.cssMaxGzipBytes - cssGzip;
console.log(
  `CSS compartilhado: ${kb(cssGzip)} KB / teto ${kb(budgets.cssMaxGzipBytes)} KB ` +
    `(folga ${kb(cssMargin)} KB)` +
    (cssOk ? "" : "  <-- ESTOUROU") +
    (singleCss ? "" : "  <-- MAIS DE UM CSS EM dist/"),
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
      css: {
        gzip: cssGzip,
        maxGzipBytes: budgets.cssMaxGzipBytes,
        margin: cssMargin,
        ok: cssOk,
        files: distCss,
        single: singleCss,
      },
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
