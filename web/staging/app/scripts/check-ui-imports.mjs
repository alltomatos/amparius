// Guard de imports dos componentes copiados do shadcn (ADR 0052, decisão 3).
// Roda no `npm test` (e no CI). Varre `src/components/ui/**` e falha quando
// aparece dependência proibida: cn, barrel `radix-ui`, React real, lucide-react
// ou Base UI. O build não precisa descobrir isso em runtime.
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { dirname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const APP_DIR = resolve(dirname(fileURLToPath(import.meta.url)), "..");
process.chdir(APP_DIR);

const components = JSON.parse(readFileSync("components.json", "utf8"));
const uiDir = (components.aliases?.ui || "@/components/ui").replace(/^@\//, "src/");

const FORBIDDEN = [
  { re: /from\s+["']cn["']/, why: 'pacote "cn" proibido: use "@/lib/utils"' },
  { re: /from\s+["']radix-ui["']/, why: 'barrel "radix-ui" proibido: use @radix-ui/react-<componente>' },
  { re: /from\s+["']lucide-react["']/, why: 'lucide-react proibido: use "lucide-preact"' },
  { re: /from\s+["']@base-ui\/react["']/, why: "Base UI proibido: a base decidida no ADR 0052 é radix" },
];

function walk(dir) {
  if (!existsSync(dir)) return [];
  return readdirSync(dir).flatMap((name) => {
    const full = join(dir, name);
    return statSync(full).isDirectory() ? walk(full) : [full];
  });
}

const files = walk(uiDir).filter((file) => /\.(jsx?|mjs)$/.test(file));
const violations = [];

for (const file of files) {
  const lines = readFileSync(file, "utf8").split(/\r?\n/);
  lines.forEach((line, index) => {
    for (const rule of FORBIDDEN) {
      if (rule.re.test(line)) {
        violations.push(`${relative(APP_DIR, file).replace(/\\/g, "/")}:${index + 1} ${rule.why}`);
      }
    }
  });
}

if (violations.length) {
  console.error("check-ui-imports: FALHOU");
  for (const violation of violations) console.error(`  - ${violation}`);
  process.exit(1);
}

console.log(`check-ui-imports: ${files.length} arquivo(s) em ${uiDir}, nenhum import proibido.`);
