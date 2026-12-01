// Normalização pós-`shadcn add` (ADR 0052, decisão 3).
//
// O registry entrega quatro desvios que não podem entrar no repositório:
//   1. `import { cn } from "cn"` -> `@/lib/utils` (o pacote npm `cn` é proibido);
//   2. barrel `from "radix-ui"` -> pacote granular `@radix-ui/react-*`
//      (o barrel não é tree-shakable e arrasta Select/Menu para todos os fluxos);
//   3. import nomeado quebrado de `@radix-ui/react-*` -> resolvido no segundo
//      passo (`named-radix-imports.mjs`), que converte namespace em nomes;
//   4. componente de função SEM `forwardRef` (bloqueio P1 da fatia 2): o
//      registry é escrito para React 19, onde `ref` é prop comum; sob Preact
//      `ref` não chega ao DOM e `<Button ref>` recebe a instância interna.
//      Este passo reescreve o componente para `React.forwardRef` e falha se
//      um componente exportado continuar sem encaminhar a ref.
//
// Este script é genérico: deriva o pacote granular do componente importado e
// FALHA ALTO (exit != 0) quando encontra um membro que não sabe normalizar.
// Nunca sai 0 deixando um `from "radix-ui"` para trás.
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const APP_DIR = resolve(dirname(fileURLToPath(import.meta.url)), "..");
process.chdir(APP_DIR);

const components = JSON.parse(readFileSync("components.json", "utf8"));
const uiAlias = components.aliases?.ui || "@/components/ui";
const utilsAlias = components.aliases?.utils || "@/lib/utils";
const uiDir = uiAlias.replace(/^@\//, "src/");

// Pacotes-raiz publicados pelo Radix. Derivamos o sufixo do membro importado
// (Dialog -> dialog, DropdownMenu -> dropdown-menu). Se não estiver aqui,
// preferimos falhar a inventar um pacote.
const RADIX_ROOTS = new Set([
  "accordion", "alert-dialog", "aspect-ratio", "avatar", "checkbox",
  "collapsible", "context-menu", "dialog", "dropdown-menu", "hover-card",
  "label", "menubar", "navigation-menu", "popover", "progress", "radio-group",
  "scroll-area", "select", "separator", "slider", "slot", "switch", "tabs",
  "toggle", "toggle-group", "toolbar", "tooltip",
]);

function kebabCase(member) {
  return member
    .replace(/([a-z0-9])([A-Z])/g, "$1-$2")
    .replace(/([A-Z])([A-Z][a-z])/g, "$1-$2")
    .toLowerCase();
}

function granularFor(member) {
  const kebab = kebabCase(member);
  return RADIX_ROOTS.has(kebab) ? `@radix-ui/react-${kebab}` : null;
}

function walk(dir) {
  if (!existsSync(dir)) return [];
  return readdirSync(dir).flatMap((name) => {
    const full = join(dir, name);
    return statSync(full).isDirectory() ? walk(full) : [full];
  });
}

const files = walk(uiDir).filter((file) => /\.(jsx?|mjs)$/.test(file));
const errors = [];
let changed = 0;
const usedPackages = new Set();

for (const file of files) {
  const original = readFileSync(file, "utf8");
  let text = original;
  const rel = file.replace(/\\/g, "/");

  text = text.replace(/from\s+["']cn["']/g, `from "${utilsAlias}"`);
  // Mesmo conjunto/nomes do lucide-react, mas sobre preact (ADR 0052, decisão 1).
  text = text.replace(/from\s+["']lucide-react["']/g, 'from "lucide-preact"');

  // Um `import { A as B, C } from "radix-ui"` pode conter vários membros.
  text = text.replace(/import\s*\{([^}]+)\}\s*from\s*["']radix-ui["'];?/g, (match, members) => {
    const imports = new Map();
    for (const raw of members.split(",")) {
      const piece = raw.trim();
      if (!piece) continue;
      const parsed = piece.match(/^(\w+)(?:\s+as\s+(\w+))?$/);
      if (!parsed) {
        errors.push(`${rel}: não sei normalizar o membro "${piece}" do barrel radix-ui`);
        continue;
      }
      const [, member, alias] = parsed;
      const local = alias || member;
      const pkg = granularFor(member);
      if (!pkg) {
        errors.push(`${rel}: não sei derivar o pacote granular do membro "${member}" (radix-ui)`);
        continue;
      }
      imports.set(local, pkg);
      usedPackages.add(pkg);
    }
    if (!imports.size) return match;
    return [...imports]
      .map(([local, pkg]) => `import * as ${local} from "${pkg}";`)
      .join("\n");
  });

  for (const match of text.matchAll(/from\s+["'](@radix-ui\/react-[\w-]+)["']/g)) {
    usedPackages.add(match[1]);
  }

  if (text !== original) {
    writeFileSync(file, text);
    changed++;
  }
}

// 4. forwardRef obrigatório em componente de função exportado.
//
// Todo binding exportado conta: `export { A, B as C }`, `export function X` e
// `export const X = ...` (arrow ou expressão de função). Sem isso, um
// componente copiado que o registry publique como `export function` ou
// `export const X = (props) => ...` passaria sem ref e quebraria em runtime.
function exportedNames(text) {
  const names = new Set();
  for (const match of text.matchAll(/export\s*\{([^}]*)\}/g)) {
    for (const raw of match[1].split(",")) {
      const piece = raw.trim();
      if (piece) names.add(piece.split(/\s+as\s+/).pop().trim());
    }
  }
  for (const match of text.matchAll(/export\s+(?:async\s+)?function\s+([A-Za-z_$][\w$]*)/g)) {
    names.add(match[1]);
  }
  for (const match of text.matchAll(/export\s+(?:const|let|var)\s+([A-Za-z_$][\w$]*)/g)) {
    names.add(match[1]);
  }
  return names;
}

/** Componente de função declarado (function ou arrow) com esse nome. */
function declaredAsFunction(text, name) {
  const fn = new RegExp(`(?:^|\\n)\\s*(?:export\\s+)?(?:async\\s+)?function\\s+${name}\\s*\\(`);
  const arrow = new RegExp(
    `(?:^|\\n)\\s*(?:export\\s+)?const\\s+${name}\\s*=\\s*(?:async\\s*)?(?:\\([^)]*\\)|[A-Za-z_$][\\w$]*)\\s*=>`,
  );
  return fn.test(text) || arrow.test(text);
}

function findBodyEnd(lines, signatureEnd) {
  // A linha de assinatura termina com o `{` que abre o corpo.
  let depth = 1;
  for (let line = signatureEnd + 1; line < lines.length; line++) {
    for (const ch of lines[line]) {
      if (ch === "{") depth++;
      else if (ch === "}") {
        depth--;
        if (depth === 0) return line;
      }
    }
  }
  return -1;
}

// Reescreve `function X({...props}) { return (<Tag ...` para
// `const X = React.forwardRef(function X({...props}, ref) { return (<Tag ref={ref} ...`
// e devolve o texto novo. Não mexe em quem já tem forwardRef (idempotente).
function applyForwardRef(text, rel, errors) {
  const exported = exportedNames(text);
  if (!exported.size) return { text, changed: false };

  const eol = text.includes("\r\n") ? "\r\n" : "\n";
  const lines = text.split(/\r?\n/);
  const out = [];
  let changed = false;

  for (let index = 0; index < lines.length; index++) {
    const line = lines[index];
    const multi = line.match(/^(export\s+)?function\s+(\w+)\s*\(\s*\{\s*$/);
    const single = line.match(/^(export\s+)?function\s+(\w+)\s*\(\s*\{[^}]*\}\s*\)\s*\{\s*$/);
    const match = multi || single;
    if (!match || !exported.has(match[2])) {
      out.push(line);
      continue;
    }

    const exportPrefix = match[1] || "";
    const name = match[2];
    if (new RegExp(`const\\s+${name}\\s*=\\s*React\\.forwardRef\\(`).test(text)) {
      out.push(line);
      continue;
    }

    let signatureEnd = index;
    if (multi) {
      signatureEnd = index;
      while (signatureEnd < lines.length && !/^\}\)\s*\{\s*$/.test(lines[signatureEnd])) signatureEnd++;
    }
    if (signatureEnd >= lines.length) {
      errors.push(`${rel}:${index + 1}: não achei o fim da assinatura de ${name}`);
      out.push(line);
      continue;
    }

    const bodyEnd = findBodyEnd(lines, signatureEnd);
    if (bodyEnd < 0) {
      errors.push(`${rel}:${index + 1}: não achei o fim do corpo de ${name}`);
      out.push(line);
      continue;
    }

    let jsxOpening = -1;
    for (let probe = signatureEnd + 1; probe < bodyEnd; probe++) {
      if (/^(\s*)return\s*\(\s*$/.test(lines[probe])) {
        const tag = lines[probe + 1] && lines[probe + 1].match(/^(\s*)<([A-Za-z][\w.]*)\s*$/);
        if (tag) {
          jsxOpening = probe + 1;
          break;
        }
      }
    }
    if (jsxOpening < 0) {
      errors.push(
        `${rel}:${index + 1}: ${name} não tem \`return (\` seguido de tag em linha própria; ` +
          "adapte o forwardRef à mão em vez de deixar o ref quebrado",
      );
      out.push(line);
      continue;
    }

    const firstLine = multi
      ? `${exportPrefix}const ${name} = React.forwardRef(function ${name}({`
      : line.replace(
          new RegExp(`^(?:export\\s+)?function\\s+${name}\\s*\\(`),
          `${exportPrefix}const ${name} = React.forwardRef(function ${name}(`,
        );
    const closingLine = multi
      ? lines[signatureEnd].replace(/^\}\)\s*\{\s*$/, "}, ref) {")
      : firstLine; // assinatura de uma linha: já reescrita abaixo

    if (single) {
      // A linha única precisa de `, ref`: reescreve a assinatura inteira.
      const rewritten = line
        .replace(
          new RegExp(`^(?:export\\s+)?function\\s+${name}\\s*\\(`),
          `${exportPrefix}const ${name} = React.forwardRef(function ${name}(`,
        )
        .replace(/\}\s*\)\s*\{\s*$/, "}, ref) {");
      out.push(rewritten);
    } else {
      out.push(firstLine);
      out.push(...lines.slice(index + 1, signatureEnd));
      out.push(closingLine);
    }

    const indent = lines[jsxOpening].match(/^(\s*)/)[1] + "  ";
    out.push(...lines.slice(signatureEnd + 1, jsxOpening + 1));
    out.push(`${indent}ref={ref}`);
    out.push(...lines.slice(jsxOpening + 1, bodyEnd));
    out.push("});");

    changed = true;
    index = bodyEnd;
  }

  let next = out.join(eol);
  if (changed && !/import\s+\*\s+as\s+React\s+from\s+["']react["'];?/.test(next)) {
    next = `import * as React from "react";${eol}` + next;
  }
  return { text: next, changed };
}

let forwardRefs = 0;
for (const file of files) {
  const original = readFileSync(file, "utf8");
  const rel = file.replace(/\\/g, "/");
  const { text, changed } = applyForwardRef(original, rel, errors);
  if (changed && text !== original) {
    writeFileSync(file, text);
    forwardRefs++;
  }
}

// Nenhum componente exportado pode ficar sem forwardRef: o teste de ref
// (tests/ui-primitives.test.jsx) falharia em runtime, mas o build tem de
// falhar antes — o próximo componente copiado não pode reintroduzir o defeito.
for (const file of files) {
  const text = readFileSync(file, "utf8");
  const rel = file.replace(/\\/g, "/");
  for (const name of exportedNames(text)) {
    // Só bindings com cara de componente (PascalCase). Helpers como
    // `buttonVariants` ficam fora — não recebem ref.
    if (!/^[A-Z]/.test(name)) continue;
    const forwarded = new RegExp(`const\\s+${name}\\s*=\\s*React\\.forwardRef\\(`).test(text);
    if (declaredAsFunction(text, name) && !forwarded) {
      errors.push(
        `${rel}: ${name} é componente de função exportado (function/arrow) sem forwardRef ` +
          "(ref não chega ao DOM)",
      );
    }
  }
}

// Nenhum arquivo pode sair com barrel ou cn: se sobrou, a normalização falhou.
for (const file of files) {
  const text = readFileSync(file, "utf8");
  const rel = file.replace(/\\/g, "/");
  if (/from\s+["']radix-ui["']/.test(text)) errors.push(`${rel}: import do barrel "radix-ui" não foi normalizado`);
  if (/from\s+["']cn["']/.test(text)) errors.push(`${rel}: import do pacote "cn" não foi normalizado`);
}

if (errors.length) {
  console.error("normalize-shadcn: FALHOU");
  for (const error of errors) console.error(`  - ${error}`);
  process.exit(1);
}

// package.json: remove as dependências proibidas e garante as granulares.
const pkg = JSON.parse(readFileSync("package.json", "utf8"));
pkg.dependencies = pkg.dependencies || {};
delete pkg.dependencies.cn;
delete pkg.dependencies["radix-ui"];

const missing = [...usedPackages].filter((name) => !pkg.dependencies[name]);
for (const name of missing) pkg.dependencies[name] = "latest";
pkg.dependencies = Object.fromEntries(Object.entries(pkg.dependencies).sort(([a], [b]) => a.localeCompare(b)));
writeFileSync("package.json", JSON.stringify(pkg, null, 2) + "\n");

const notInstalled = [...usedPackages].filter(
  (name) => !existsSync(join("node_modules", name, "package.json")),
);
if (missing.length || notInstalled.length) {
  const args = ["install", "--no-audit", "--no-fund", ...new Set([...missing, ...notInstalled])];
  execFileSync(process.platform === "win32" ? "npm.cmd" : "npm", args, { stdio: "inherit" });
}

// Troca "latest" pela versão efetivamente instalada (lockfile reprodutível).
const after = JSON.parse(readFileSync("package.json", "utf8"));
let versionChanged = false;
for (const name of usedPackages) {
  const installed = join("node_modules", name, "package.json");
  if (!existsSync(installed)) {
    console.error(`normalize-shadcn: ${name} não está instalado após npm install`);
    process.exit(1);
  }
  const version = JSON.parse(readFileSync(installed, "utf8")).version;
  if (after.dependencies[name] === "latest" || after.dependencies[name] === "*") {
    after.dependencies[name] = `^${version}`;
    versionChanged = true;
  }
}
if (versionChanged) writeFileSync("package.json", JSON.stringify(after, null, 2) + "\n");

console.log(
  `normalize-shadcn: ${changed} arquivo(s) alterado(s), ${forwardRefs} com forwardRef, ` +
    `${usedPackages.size} pacote(s) granular(es), sem barrel/cn.`,
);
