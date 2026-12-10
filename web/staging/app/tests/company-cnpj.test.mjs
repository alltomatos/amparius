// #260 FIN-UI-00: máscara e dígito verificador do CNPJ no cliente.
// O servidor continua sendo a autoridade; aqui se prova a máscara progressiva,
// o DV numérico e o alfanumérico (2026) e a raiz usada na filial.
import assert from "node:assert/strict";
import { test } from "node:test";
import {
  documentDigits,
  documentRoot,
  formatDocument,
  isValidDocument,
  sameRoot,
} from "../src/modules/configuracoes/company-cnpj.js";

test("máscara progressiva 00.000.000/0000-00", () => {
  assert.equal(formatDocument(""), "");
  assert.equal(formatDocument("1"), "1");
  assert.equal(formatDocument("11"), "11");
  assert.equal(formatDocument("112"), "11.2");
  assert.equal(formatDocument("11222"), "11.222");
  assert.equal(formatDocument("11222333"), "11.222.333");
  assert.equal(formatDocument("112223330001"), "11.222.333/0001");
  assert.equal(formatDocument("11222333000181"), "11.222.333/0001-81");
  assert.equal(formatDocument("11.222.333/0001-81"), "11.222.333/0001-81");
  assert.equal(formatDocument("11 222 333 0001 81").length, 18);
});

test("normaliza para caixa alta e no máximo 14 posições", () => {
  assert.equal(documentDigits("12abc34501de56"), "12ABC34501DE56");
  assert.equal(documentDigits("11.222.333/0001-81"), "11222333000181");
  assert.equal(documentDigits("112223330001819999"), "11222333000181");
  assert.equal(documentDigits(null), "");
});

test("aceita CNPJ numérico e alfanumérico com DV correto", () => {
  assert.equal(isValidDocument("11.222.333/0001-81"), true);
  assert.equal(isValidDocument("11222333000181"), true);
  // Alfanumérico 2026 calculado pela tabela oficial (charCode - 48).
  assert.equal(isValidDocument("12ABC34501DE35"), true);
  assert.equal(isValidDocument("12.ABC.345/01DE-35"), true);
});

test("recusa DV errado, tamanho errado e sequência não atribuível", () => {
  assert.equal(isValidDocument("11.222.333/0001-80"), false);
  assert.equal(isValidDocument("12ABC34501DE36"), false);
  assert.equal(isValidDocument("1122233300018"), false);
  assert.equal(isValidDocument("00000000000000"), false);
  assert.equal(isValidDocument("11111111111111"), false);
  assert.equal(isValidDocument(""), false);
  assert.equal(isValidDocument("11.222.333/0001-8A"), false);
});

test("raiz do CNPJ alimenta a regra da filial", () => {
  assert.equal(documentRoot("11.222.333/0001-81"), "11222333");
  assert.equal(documentRoot("112223"), "");
  assert.equal(sameRoot("11.222.333/0001-81", "11.222.333/0002-70"), true);
  assert.equal(sameRoot("11.222.333/0001-81", "45.723.174/0001-10"), false);
  assert.equal(sameRoot("11.222.333/0001-81", ""), false);
});
