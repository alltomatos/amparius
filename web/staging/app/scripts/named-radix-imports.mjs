// Passo 2 da normalização: namespace do Radix -> imports nomeados (ADR 0052).
//
// `import * as DialogPrimitive from "@radix-ui/react-dialog"` funciona, mas
// mantém todos os exports vivos e deixa `X.Provider` ambíguo em pacotes onde o
// root e o namespace têm o mesmo nome (react-tooltip). Convertemos para nomes
// realmente usados (`Root as DialogPrimitiveRoot`, ...), o que reduz bundle e
// remove a armadilha.
//
// IDEMPOTENTE: depois da primeira passada não existe mais `import * as`, então
// rodar de novo não altera nada (o teste de idempotência cobre isso).
import { existsSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const APP_DIR = resolve(dirname(fileURLToPath(import.meta.url)), "..");
process.chdir(APP_DIR);

const components = JSON.parse(readFileSync("components.json", "utf8"));
const uiDir = (components.aliases?.ui || "@/components/ui").replace(/^@\//, "src/");

function walk(dir) {
  if (!existsSync(dir)) return [];
  return readdirSync(dir).flatMap((name) => {
    const full = join(dir, name);
    return statSync(full).isDirectory() ? walk(full) : [full];
  });
}

let changed = 0;

for (const file of walk(uiDir).filter((full) => /\.(jsx?|mjs)$/.test(full))) {
  const original = readFileSync(file, "utf8");
  let text = original;

  text = text.replace(
    /import\s*\*\s*as\s+(\w+)\s+from\s+["'](@radix-ui\/react-[\w-]+)["'];?\n?/g,
    (statement, alias, pkg) => {
      const members = new Set();
      for (const match of text.matchAll(new RegExp(`\\b${alias}\\.(\\w+)`, "g"))) {
        members.add(match[1]);
      }
      if (!members.size) return statement;

      const list = [...members].sort();
      const named = list.map((member) => `${member} as ${alias}${member}`).join(", ");
      return `import { ${named} } from "${pkg}";\n`;
    },
  );

  // Segunda passada: `Alias.Member` residual -> `AliasMember`. O
  // String.replace acima devolve uma string montada a partir do texto
  // original, então as substituições de corpo feitas dentro do callback não
  // sobrevivem; derivamos o prefixo do import nomeado já gravado.
  const importRe = /import\s*\{([^}]+)\}\s*from\s*["']@radix-ui\/react-[\w-]+["'];?/g;
  for (const match of text.matchAll(importRe)) {
    for (const pair of match[1].split(",")) {
      const parsed = pair.trim().match(/^(\w+)\s+as\s+(\w+)$/);
      if (!parsed) continue;
      const [, member, local] = parsed;
      const prefix = local.slice(0, local.length - member.length);
      if (!prefix) continue;
      text = text.replace(new RegExp(`\\b${prefix}\\.${member}\\b`, "g"), local);
    }
  }

  if (text !== original) {
    writeFileSync(file, text);
    changed++;
  }
}

console.log(`named-radix-imports: ${changed} arquivo(s) alterado(s).`);
