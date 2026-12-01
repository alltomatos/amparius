import { defineConfig } from "vitest/config";

export default defineConfig({
  // Vite 8 usa Oxc no lugar do esbuild: `esbuild.jsx` é ignorado.
  oxc: { jsx: { runtime: "automatic", importSource: "preact" } },
  resolve: {
    dedupe: [
      "preact",
      "preact/compat",
      "preact/hooks",
      "preact/jsx-runtime",
      "preact/jsx-dev-runtime",
    ],
    // Libs do Radix têm main CJS e module ESM. Com "module" primeiro, o alias
    // react -> preact/compat vale; com "main" o require("react") seria nativo.
    mainFields: ["module", "jsnext:main", "jsnext", "main"],
    alias: [
      { find: "react/jsx-runtime", replacement: "preact/jsx-runtime" },
      { find: "react/jsx-dev-runtime", replacement: "preact/jsx-dev-runtime" },
      { find: "react-dom/client", replacement: "preact/compat/client" },
      { find: "react-dom", replacement: "preact/compat" },
      { find: "react", replacement: "preact/compat" },
      { find: "lucide-react", replacement: "lucide-preact" },
      { find: /^@\//, replacement: `${process.cwd()}/src/` },
    ],
  },
  ssr: {
    resolve: { mainFields: ["module", "jsnext:main", "jsnext", "main"] },
  },
  test: {
    environment: "jsdom",
    globals: true,
    setupFiles: ["./tests/setup.js"],
    include: ["tests/**/*.test.jsx"],
    css: false,
    server: { deps: { inline: true } },
  },
});
