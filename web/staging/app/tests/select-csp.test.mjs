// CSP do Select: o build só passa se a string injetada pelo pacote instalado
// continuar com o mesmo sha256 combinado com o CI/CD. O Caddyfile não é
// editado aqui — o teste existe para o header nunca ficar velho em silêncio.
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  EXPECTED_SELECT_STYLE_HASH,
  checkSelectCsp,
  sha256Hash,
} from "../scripts/select-csp.mjs";

test("hash do CSS do viewport do Select bate com o header combinado", () => {
  const result = checkSelectCsp();
  assert.ok(result.ok, result.reason || `${result.hash} != ${result.expected}`);
  assert.equal(result.hash, EXPECTED_SELECT_STYLE_HASH);
  assert.match(result.css, /^\[data-radix-select-viewport\]\{/);
});

test("sha256 é base64 do conteúdo UTF-8", () => {
  assert.equal(
    sha256Hash("abc"),
    "sha256-ungWv48Bz+pBQUDeXa4iI7ADYaOWF3qctBD/YfIAFa0=",
  );
});
