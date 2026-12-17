import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

const caddy = readFileSync(new URL("../../../deploy/staging/Caddyfile", import.meta.url), "utf8");

// Blocos de matcher do Caddyfile: "@nome { method X ... path/path_regexp Y }".
const blocks = [...caddy.matchAll(/(?:^|\n)\t@([a-z0-9_]+) \{([\s\S]*?)\n\t\}/g)].map(([, name, body]) => {
  const method = body.match(/^\s*method\s+(\w+)\s*$/m)?.[1];
  const paths = body.match(/^\s*path\s+(.+)$/m)?.[1].trim().split(/\s+/);
  const regex = body.match(/^\s*path_regexp\s+(.+)$/m)?.[1].trim();
  return { name, method, paths, regex };
});

function allows(method, path) {
  return blocks.some(
    (b) => b.method === method && (b.paths?.includes(path) || (b.regex && new RegExp(b.regex).test(path))),
  );
}

const financeList = blocks.find((b) => b.name === "finance_list");

test("matcher @finance_list encontrado", () => assert.ok(financeList));

test("libera GET /v1/finance/titles/duplicates", () => {
  assert.ok(financeList.paths.includes("/v1/finance/titles/duplicates"));
  assert.ok(allows("GET", "/v1/finance/titles/duplicates"));
});

const open = [
  ["GET", "/v1/finance/titles"],
  ["GET", "/v1/parties"],
  ["GET", "/v1/finance/cash-sessions"],
];
const closed = [
  ["GET", "/v1/finance/titles/duplicates/0123abcd-0123-4abc-8def-0123456789ab"],
  ["GET", "/v1/finance/titles/duplicates/x"],
  ["GET", "/v1/finance/titles/duplicatesX"],
  ["POST", "/v1/finance/titles/duplicates"],
  ["PUT", "/v1/finance/titles/duplicates"],
  ["DELETE", "/v1/finance/titles/duplicates"],
  ["GET", "/v1/finance/payment-thresholds/duplicates"],
];

for (const [m, p] of open) test(`continua liberando ${m} ${p}`, () => assert.ok(allows(m, p)));
for (const [m, p] of closed) test(`mantem fechada ${m} ${p}`, () => assert.ok(!allows(m, p)));

// pK2PIlMh: o Caixa le o pedido vinculado (GET /v1/finance/approvals/{id}).
const approvalDetail = [
  "GET",
  "/v1/finance/approvals/0123abcd-0123-4abc-8def-0123456789ab",
];
test(`libera ${approvalDetail[0]} ${approvalDetail[1]}`, () => assert.ok(allows(...approvalDetail)));

const approvalDetailClosed = [
  ["GET", "/v1/finance/approvals/0123abcd-0123-4abc-8def-0123456789ab/note"],
  ["GET", "/v1/finance/approvals/x"],
  ["PUT", "/v1/finance/approvals/0123abcd-0123-4abc-8def-0123456789ab"],
];
for (const [m, p] of approvalDetailClosed)
  test(`mantem fechada ${m} ${p}`, () => assert.ok(!allows(m, p)));

// F1 (Contas a receber): previa oficial de baixa por parcela.
const titleId = "0123abcd-0123-4abc-8def-0123456789ab";
const installmentId = "9876fedc-9876-4fed-8abc-9876543210fe";
const receivablePreview = [
  "GET",
  `/v1/finance/titles/${titleId}/installments/${installmentId}/settlement-preview`,
];
test(`libera ${receivablePreview[0]} ${receivablePreview[1]}`, () => assert.ok(allows(...receivablePreview)));

const receivablePreviewClosed = [
  ["POST", receivablePreview[1]],
  ["PUT", receivablePreview[1]],
  ["GET", `/v1/finance/titles/${titleId}/installments/x/settlement-preview`],
  ["GET", `/v1/finance/titles/x/installments/${installmentId}/settlement-preview`],
  ["GET", `/v1/finance/titles/${titleId}/installments/${installmentId}/settlement-preview/extra`],
  ["GET", `/v1/finance/titles/${titleId}/installments/${installmentId}/settlement-preview/`],
  ["GET", `/v1/finance/titles/${titleId}/settlement-preview`],
];
for (const [m, p] of receivablePreviewClosed)
  test(`mantem fechada ${m} ${p}`, () => assert.ok(!allows(m, p)));

// F2 fatia 2 (xxTlZHo6/#269): Pagamentos somente leitura (lista e detalhe).
const paymentId = "11112222-3333-4444-8555-666677778888";
test(`libera GET /v1/finance/payments`, () => assert.ok(financeList.paths.includes("/v1/finance/payments")));
test(`libera GET /v1/finance/payments/${paymentId}`, () => assert.ok(allows("GET", `/v1/finance/payments/${paymentId}`)));
test("mantem POST /v1/finance/payments existente", () => assert.ok(allows("POST", "/v1/finance/payments")));

const paymentsClosed = [
  ["GET", "/v1/finance/payments/x"],
  ["GET", `/v1/finance/payments/${paymentId}/`],
  ["GET", `/v1/finance/payments/${paymentId}/extra`],
  ["PUT", "/v1/finance/payments"],
  ["PUT", `/v1/finance/payments/${paymentId}`],
  ["PATCH", `/v1/finance/payments/${paymentId}`],
  ["DELETE", `/v1/finance/payments/${paymentId}`],
  ["POST", `/v1/finance/payments/${paymentId}`],
];
for (const [m, p] of paymentsClosed)
  test(`mantem fechada ${m} ${p}`, () => assert.ok(!allows(m, p)));

// F2 fatia 4 (eqeroRDX/#270): exportação CSV de Pagamentos (path exato GET).
test("libera GET /v1/finance/payments/export.csv", () => {
  assert.ok(financeList.paths.includes("/v1/finance/payments/export.csv"));
  assert.ok(allows("GET", "/v1/finance/payments/export.csv"));
});
const paymentExportClosed = [
  ["POST", "/v1/finance/payments/export.csv"],
  ["PUT", "/v1/finance/payments/export.csv"],
  ["DELETE", "/v1/finance/payments/export.csv"],
  ["GET", "/v1/finance/payments/export.csv/"],
  ["GET", "/v1/finance/payments/export.csv/extra"],
  ["GET", "/v1/finance/payments/export.csvx"],
  ["GET", "/v1/finance/payments/x/export.csv"],
];
for (const [m, p] of paymentExportClosed)
  test(`mantem fechada ${m} ${p}`, () => assert.ok(!allows(m, p)));

// Estorno auditado de baixa (ADR 0066, issue #284, migration 0077).
const reversal = ["POST", `/v1/finance/payments/${paymentId}/reversal`];
test(`libera ${reversal[0]} ${reversal[1]}`, () => assert.ok(allows(...reversal)));

const reversalClosed = [
  ["GET", `/v1/finance/payments/${paymentId}/reversal`],
  ["PUT", `/v1/finance/payments/${paymentId}/reversal`],
  ["DELETE", `/v1/finance/payments/${paymentId}/reversal`],
  ["POST", `/v1/finance/payments/${paymentId}/reversal/extra`],
  ["POST", `/v1/finance/payments/${paymentId}/reversal/`],
  ["POST", "/v1/finance/payments/x/reversal"],
];
for (const [m, p] of reversalClosed)
  test(`mantem fechada ${m} ${p}`, () => assert.ok(!allows(m, p)));

// #271 (FIN-UI-12): listagem transversal de parcelas (path exato GET).
test("libera GET /v1/finance/installments", () => {
  assert.ok(financeList.paths.includes("/v1/finance/installments"));
  assert.ok(allows("GET", "/v1/finance/installments"));
});
const installmentsClosed = [
  ["GET", `/v1/finance/installments/${installmentId}`],
  ["GET", "/v1/finance/installments/"],
  ["GET", "/v1/finance/installments/extra"],
  ["GET", "/v1/finance/installmentsX"],
  ["POST", "/v1/finance/installments"],
  ["PUT", "/v1/finance/installments"],
  ["PATCH", "/v1/finance/installments"],
  ["DELETE", "/v1/finance/installments"],
];
for (const [m, p] of installmentsClosed)
  test(`mantem fechada ${m} ${p}`, () => assert.ok(!allows(m, p)));

// #272: categorias gerenciais (lista, criacao, edicao e reclassificacao de titulo).
const categoryId = "0123abcd-0123-4abc-8def-0123456789ab";
const categoryOpen = [
  ["GET", "/v1/finance/categories"],
  ["GET", "/v1/finance/cost-centers"],
  ["POST", "/v1/finance/categories"],
  ["PATCH", `/v1/finance/categories/${categoryId}`],
  ["PATCH", `/v1/finance/titles/${titleId}/category`],
];
const categoryClosed = [
  ["POST", "/v1/finance/cost-centers"],
  ["GET", "/v1/finance/cost-centers/extra"],
  ["DELETE", `/v1/finance/categories/${categoryId}`],
  ["PUT", "/v1/finance/categories"],
  ["GET", `/v1/finance/categories/${categoryId}`],
  ["PATCH", "/v1/finance/categories/x"],
  ["POST", `/v1/finance/titles/${titleId}/category`],
  ["PATCH", `/v1/finance/titles/${titleId}/category/x`],
];
for (const [m, p] of categoryOpen) test(`libera ${m} ${p}`, () => assert.ok(allows(m, p)));
for (const [m, p] of categoryClosed) test(`mantem fechada ${m} ${p}`, () => assert.ok(!allows(m, p)));

// #273 B: histórico aceita apenas GET e UUID de título no caminho exato.
const costCenterHistory = "/v1/finance/titles/01900000-0000-7000-8000-000000000001/cost-center-history";
test("libera GET do histórico de centro de custo", () => assert.ok(allows("GET", costCenterHistory)));
test("bloqueia PATCH do histórico de centro de custo", () => assert.ok(!allows("PATCH", costCenterHistory)));
test("bloqueia DELETE do histórico de centro de custo", () => assert.ok(!allows("DELETE", costCenterHistory)));
test("bloqueia histórico com UUID inválido", () => assert.ok(!allows("GET", "/v1/finance/titles/invalido/cost-center-history")));
test("bloqueia segmento adicional no histórico", () => assert.ok(!allows("GET", costCenterHistory + "/extra")));

// #274 (FIN-UI-15): contas bancárias — GET/POST exatos, sem detalhe/PATCH.
const bankAccounts = "/v1/finance/bank-accounts";
const financeCreate = blocks.find((b) => b.name === "finance_create");
test("libera GET e POST exatos de contas bancárias", () => {
  assert.ok(financeList.paths.includes(bankAccounts));
  assert.ok(financeCreate?.paths.includes(bankAccounts));
  assert.ok(allows("GET", bankAccounts));
  assert.ok(allows("POST", bankAccounts));
});
test("não libera contas bancárias em método trocado nem em finance_detail", () => {
  assert.ok(!financeList.paths.includes(bankAccounts + "/x"));
  assert.ok(!financeCreate?.paths.includes(bankAccounts + "/x"));
  assert.ok(!allows("POST", bankAccounts + "/x"));
  assert.ok(!allows("GET", bankAccounts + "/extra"));
  const financeDetail = blocks.find((b) => b.name === "finance_detail");
  assert.ok(!new RegExp(financeDetail.regex).test(bankAccounts));
  assert.ok(!new RegExp(financeDetail.regex).test(bankAccounts + "/" + "0123abcd-0123-4abc-8def-0123456789ab"));
});
test("bloqueia métodos e caminhos malformados para contas bancárias", () => {
  for (const method of ["PATCH", "PUT", "DELETE", "HEAD", "OPTIONS"]) {
    assert.ok(!allows(method, bankAccounts));
  }
  for (const method of ["GET", "POST"]) {
    for (const path of [
      bankAccounts + "/",
      bankAccounts + "/extra",
      bankAccounts + "X",
      bankAccounts + "/0123abcd-0123-4abc-8def-0123456789ab",
      "/v1/finance/bank-account",
      "/v1/finance/BANK-ACCOUNTS",
      "/v1//finance/bank-accounts",
    ]) {
      assert.ok(!allows(method, path), `${method} ${path} não deveria casar allowlist`);
    }
  }
});
test("POST de contas bancárias usa o limite de 4 KB do @finance_create", () => {
  assert.ok(financeCreate?.paths.includes(bankAccounts));
  assert.ok(!blocks.find((b) => b.name === "finance_list")?.paths.includes(bankAccounts + "/extra"));
  assert.match(caddy, /handle @finance_create \{\s*request_body \{\s*max_size 4KB/);
});
test("projeção de fluxo projetado continua em GET exato na allowlist", () => {
  assert.ok(financeList.paths.includes("/v1/finance/cash-flow"));
  assert.ok(allows("GET", "/v1/finance/cash-flow"));
  assert.ok(!allows("POST", "/v1/finance/cash-flow"));
  for (const path of ["/v1/finance/cash-flow/", "/v1/finance/cash-flow/extra", "/v1/finance/cash-flowX"]) {
    assert.ok(!allows("GET", path), `GET ${path} não deveria casar allowlist`);
  }
});
