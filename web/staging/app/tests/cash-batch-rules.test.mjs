// Regras puras do lote de tesouraria (#277): tolerância, erros, lista e corpo
// incremental de /count.
import assert from "node:assert/strict";
import { test } from "node:test";
import {
  approvalHref, batchCloseApproval, batchErrorView, buildCountPayload, canCloseBatch, candidateSessions,
  hasPermission, isCancellable, listState, toleranceView,
} from "../src/modules/financeiro/cash-batch.js";

test("tolerância: null/null nunca vira o texto de 0/none", () => {
  assert.equal(toleranceView(null, null).kind, "unknownLegacy");
  assert.equal(toleranceView(0n, "none").kind, "none");
  assert.equal(toleranceView(500n, "company").kind, "level");
  assert.equal(toleranceView(500n, "tenant").level, "tenant");
});

test("erros: texto único por código e flags", () => {
  assert.equal(batchErrorView({ code: "FINANCE_COMPANY_MISMATCH" }).flag, "companyMismatch");
  assert.equal(batchErrorView({ code: "VERSION_CONFLICT" }).flag, "reload");
  assert.equal(batchErrorView({ code: "CASH_BATCH_INVALID_STATE" }).key, "finance.cashBatch.close.invalidState");
  assert.equal(batchErrorView({ code: "x" }, { online: false }).key, "finance.cashBatch.offlineBlocked");
  assert.equal(batchErrorView({ code: "SELF_APPROVAL_NOT_ALLOWED" }).key, "finance.cashBatch.selfApprovalBlocked");
  assert.equal(batchErrorView({ code: "PERMISSION_DENIED" }).key, "finance.cashBatch.forbidden");
  assert.equal(batchErrorView({ code: "FINANCE_REFERENCE_NOT_FOUND" }).key, "finance.common.notFound");
});

test("inelegível: com session_id nomeia ponto+data; sem, usa texto de grupo", () => {
  const err = { code: "CASH_BATCH_SESSION_INELIGIBLE", details: { session_id: "s1" } };
  const ok = batchErrorView(err, { context: "create", resolveSession: () => ({ ponto: "Loja 1", fechamento: "01/12" }) });
  assert.equal(ok.key, "finance.cashBatch.create.ineligibleSession");
  assert.equal(ok.sessionId, "s1");
  assert.equal(batchErrorView({ code: err.code }, { context: "create", resolveSession: () => null }).key,
    "finance.cashBatch.create.ineligibleGroup");
  assert.equal(batchErrorView(err, { context: "add" }).key, "finance.cashBatch.addSession.ineligible");
});

test("aprovação vem do approval_id da raiz, nunca de details.id", () => {
  const err = { code: "CASH_TOLERANCE_EXCEEDED", approvalId: "ap-1", details: { id: "lote-9" }, toleranceAppliedLevel: null, toleranceAppliedCents: null };
  assert.equal(batchCloseApproval(err).approvalId, "ap-1");
  assert.equal(batchCloseApproval({ code: "CASH_TOLERANCE_EXCEEDED", details: { id: "lote-9" } }), null);
  assert.equal(approvalHref("ap-1"), "#/m/financeiro/aprovacoes?id=ap-1");
});

test("lista: página cheia nunca prova vazio", () => {
  const full = Array.from({ length: 3 }, (_, i) => ({ id: String(i), companyId: "outra" }));
  assert.equal(listState(full, "a", 3).empty, false);
  assert.equal(listState(full, "a", 3).emptyButTruncated, true);
  assert.equal(listState([], "a", 3).empty, true);
});

test("candidatas: só fechadas de ponto da empresa, nunca legacy", () => {
  const points = [{ id: "p", company_id: "a", code: "01" }, { id: "l", company_id: "a", code: "legacy" }, { id: "o", company_id: "b", code: "02" }];
  const sessions = ["p", "l", "o"].map((pointId) => ({ id: "s" + pointId, pointId, status: "closed" }))
    .concat([{ id: "aberta", pointId: "p", status: "open" }]);
  assert.deepEqual(candidateSessions(sessions, points, "a").map((s) => s.id), ["sp"]);
});

test("fechar exige todas as formas contadas; cancelar não vale após importar", () => {
  const item = { sessionId: "s", releasedAt: null };
  assert.equal(canCloseBatch({ status: "draft", items: [item], methods: [{ counted: true }, { counted: false }] }), false);
  assert.equal(canCloseBatch({ status: "draft", items: [item], methods: [{ counted: true }] }), true);
  assert.equal(isCancellable({ status: "imported" }), false);
  assert.equal(hasPermission({ effectivePermissions: ["finance:read"] }, "finance:write"), false);
});

test("contagem é incremental: só o que mudou, zero é valor válido", () => {
  const batch = {
    items: [{ sessionId: "s1", justification: "" }],
    methods: [
      { method: "cash", counted: true, countedCents: 1000n, justification: "" },
      { method: "pix", counted: false, countedCents: null, justification: "" },
    ],
  };
  const same = buildCountPayload(batch, { methods: { cash: { cents: 1000n } } });
  assert.deepEqual(same.methods, []);
  const zero = buildCountPayload(batch, { methods: { pix: { cents: 0n, justification: "" } }, items: { s1: " motivo " } });
  assert.deepEqual(zero.methods, [{ method: "pix", countedCents: 0n, justification: "" }]);
  assert.deepEqual(zero.items, [{ sessionId: "s1", justification: "motivo" }]);
});
