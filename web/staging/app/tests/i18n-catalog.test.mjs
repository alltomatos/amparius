import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

const catalog = (name) => JSON.parse(readFileSync(new URL(`../src/locales/${name}.json`, import.meta.url), "utf8"));

for (const [base, prefix] of [["login", "login."], ["shell", ""], ["finance", "finance."]]) {
  test(`os catálogos de ${base} têm as mesmas chaves e parâmetros`, () => {
    const fallback = catalog(`${base}.pt-BR`);
    for (const locale of ["pt-PT", "es-419"]) {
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
