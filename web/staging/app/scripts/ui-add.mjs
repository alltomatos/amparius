// `npm run ui:add <componente...>` (ADR 0052, decisão 3): encadeia
// shadcn add -> normalize -> named -> check-ui-imports -> build.
// O passo não depende de memória humana nem de npx remoto: usa o binário do
// shadcn já instalado no projeto.
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const APP_DIR = resolve(dirname(fileURLToPath(import.meta.url)), "..");
process.chdir(APP_DIR);

const names = process.argv.slice(2);
if (!names.length) {
  console.error("uso: npm run ui:add <componente...>   (ex.: npm run ui:add button dialog)");
  process.exit(1);
}

function run(label, args) {
  console.log(`\n[ui:add] ${label}`);
  execFileSync(process.execPath, args, { stdio: "inherit" });
}

function shadcnBin() {
  const pkgPath = join(APP_DIR, "node_modules", "shadcn", "package.json");
  if (!existsSync(pkgPath)) {
    console.error("shadcn não instalado: rode `npm ci` antes de ui:add.");
    process.exit(1);
  }
  const pkg = JSON.parse(readFileSync(pkgPath, "utf8"));
  const bin = typeof pkg.bin === "string" ? pkg.bin : pkg.bin?.shadcn;
  if (!bin) {
    console.error("shadcn/package.json sem binário `shadcn`.");
    process.exit(1);
  }
  return join(dirname(pkgPath), bin);
}

function vitestBin() {
  const pkgPath = join(APP_DIR, "node_modules", "vitest", "package.json");
  if (!existsSync(pkgPath)) {
    console.error("vitest não instalado: rode `npm ci` antes de ui:add.");
    process.exit(1);
  }
  const pkg = JSON.parse(readFileSync(pkgPath, "utf8"));
  const bin = typeof pkg.bin === "string" ? pkg.bin : pkg.bin?.vitest;
  if (!bin) {
    console.error("vitest/package.json sem binário `vitest`.");
    process.exit(1);
  }
  return join(dirname(pkgPath), bin);
}

// O CLI é o primeiro passo; `--yes` evita prompt em CI e `--overwrite` deixa a
// execução repetível.
execFileSync(process.execPath, [shadcnBin(), "add", ...names, "--yes", "--overwrite"], {
  stdio: "inherit",
});

run("normalize-shadcn (imports + forwardRef)", ["scripts/normalize-shadcn.mjs"]);
run("named-radix-imports", ["scripts/named-radix-imports.mjs"]);
run("check-ui-imports", ["scripts/check-ui-imports.mjs"]);
run("build", ["build.mjs"]);
// Componente novo só está "pronto" se os testes passarem: o guard de ref
// (tests/ui-ref-guard) e os primitivos são exercitados aqui, não só no CI.
execFileSync(process.execPath, [vitestBin(), "run"], { stdio: "inherit" });
console.log("\n[ui:add] concluído.");
