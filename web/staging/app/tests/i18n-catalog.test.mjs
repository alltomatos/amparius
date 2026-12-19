import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { test } from "node:test";
import { SESSION_EXPIRED_COPY } from "../src/locales/session-expired.js";

const catalog = (name) => JSON.parse(readFileSync(new URL(`../src/locales/${name}.json`, import.meta.url), "utf8"));

for (const [base, prefix] of [["login", "login."], ["shell", ""], ["finance", "finance."]]) {
  test(`os catálogos de ${base} têm as mesmas chaves e parâmetros`, () => {
    const fallback = catalog(`${base}.pt-BR`);
    if (base === "finance") {
      Object.assign(fallback, catalog("finance-approvals.pt-BR"), catalog("finance-cash-tolerance.pt-BR"));
      // #269: o fallback de Pagamentos tem cobertura própria em payments-panel.test.jsx.
      for (const key of Object.keys(fallback)) {
        // #273: centro de custo tem textos pt-BR nesta entrega.
        if (key.startsWith("finance.payments.") || key.startsWith("finance.costCenter.") ||
            key.startsWith("finance.bankAccounts.") || key.startsWith("finance.cashPoints.") ||
            // #277: lote de tesouraria só em pt-BR (es-419 adiado, decisão de 10/12/2026).
            key.startsWith("finance.cashBatch.") || key.startsWith("finance.common.")) delete fallback[key];
      }
    }
    for (const locale of ["es-419"]) {
      const messages = catalog(prefix + locale);
      assert.deepEqual(Object.keys(messages).sort(), Object.keys(fallback).sort());
      const parameters = (text) => [...text.matchAll(/\{(\w+)\}/g)].map((match) => match[1]).sort();
      for (const [key, value] of Object.entries(fallback)) {
        assert.ok(messages[key].trim(), `${locale}: ${key}`);
        assert.deepEqual(parameters(messages[key]), parameters(value), `${locale}: ${key}`);
      }
    }
  });
}

test("os catálogos do RBAC (access-lifecycle) têm as mesmas chaves e parâmetros", () => {
  const read = (name) => JSON.parse(readFileSync(new URL(
    `../src/modules/configuracoes/access-lifecycle.${name}.json`, import.meta.url), "utf8"));
  const fallback = read("pt-BR");
  const messages = read("es-419");
  assert.deepEqual(Object.keys(messages).sort(), Object.keys(fallback).sort());
  const parameters = (text) => [...text.matchAll(/\{(\w+)\}/g)].map((match) => match[1]).sort();
  for (const [key, value] of Object.entries(fallback)) {
    assert.ok(messages[key].trim(), `es-419: ${key}`);
    assert.deepEqual(parameters(messages[key]), parameters(value), `es-419: ${key}`);
  }
});

test("a faixa de sessão expirada bate com os catálogos de login", () => {
  for (const locale of ["pt-BR", "es-419"]) {
    assert.equal(SESSION_EXPIRED_COPY[locale], catalog(`login.${locale}`)["auth.login.session_expired"], locale);
  }
});

test("o client web não publica catálogos nem textos de interface em pt-PT", () => {
  const source = new URL("../src/", import.meta.url);
  const legacy = /pt-PT|Prestações|Terminar sessão|Registar movimento|utilizador|palavra-passe/iu;
  for (const file of readdirSync(source, { recursive: true, withFileTypes: true })) {
    if (!file.isFile()) continue;
    assert.doesNotMatch(file.name, legacy);
    assert.doesNotMatch(readFileSync(file.parentPath + "/" + file.name, "utf8"), legacy, file.name);
  }
});
