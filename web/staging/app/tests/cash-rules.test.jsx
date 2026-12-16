// Regras puras da tela de Caixa: dinheiro em centavos (BigInt), diferença com
// sinal/palavra, permissão de escrita e tradução dos erros de domínio.
import { describe, expect, it } from "vitest";

import {
  canWriteFinance,
  cashCloseApproval,
  centsToWire,
  differenceView,
  newIdempotencyKey,
  parseAmountToCents,
  previewDifference,
  toCents,
  writeErrorMessage,
} from "@/modules/financeiro/cash";

describe("parseAmountToCents", () => {
  it.each([
    ["780,50", 78050n],
    ["780.50", 78050n],
    ["1.234,56", 123456n],
    ["R$ 1.234,56", 123456n],
    ["800", 80000n],
    ["0,00", 0n],
    ["0", 0n],
  ])("converte %s em %s centavos", (input, expected) => {
    const result = parseAmountToCents(input);
    expect(result.error).toBeUndefined();
    expect(result.cents).toBe(expected);
  });

  it.each([[""], ["   "], ["abc"], ["1,234"], ["1.2.3,4"], ["-10,00"]])(
    "recusa %s sem inventar valor",
    (input) => {
      expect(parseAmountToCents(input).error).toBeTruthy();
    },
  );

  it("movimento exige valor maior que zero; abertura e contagem aceitam zero", () => {
    expect(parseAmountToCents("0,00", { positive: true }).error).toMatch(/maior que zero/);
    expect(parseAmountToCents("0,00").cents).toBe(0n);
  });
});

describe("centavos", () => {
  it("normaliza BigInt, número inteiro e string, e recusa float", () => {
    expect(toCents(100n)).toBe(100n);
    expect(toCents(100)).toBe(100n);
    expect(toCents("100")).toBe(100n);
    expect(toCents(null)).toBeNull();
    expect(() => toCents(10.5)).toThrow();
  });

  it("envia ao backend como inteiro seguro", () => {
    expect(centsToWire(78050n)).toBe(78050);
    expect(centsToWire(78050)).toBe(78050);
  });

  it("previewDifference é contado − esperado, sem float", () => {
    expect(previewDifference(78050n, 80000n)).toBe(-1950n);
    expect(previewDifference(80000n, 80000n)).toBe(0n);
    expect(previewDifference(null, 80000n)).toBeNull();
  });
});

describe("differenceView", () => {
  it("negativa: seta ▼, sinal negativo e a palavra 'Faltou'", () => {
    const view = differenceView(-1950n);
    expect(view.symbol).toBe("▼");
    expect(view.tone).toBe("negative");
    expect(view.words).toBe("Faltou");
    expect(view.text.replace(/\u00a0/g, " ")).toBe("−R$ 19,50");
  });

  it("positiva: seta ▲ e 'Sobrou'", () => {
    const view = differenceView(500n);
    expect(view.symbol).toBe("▲");
    expect(view.tone).toBe("positive");
    expect(view.words).toBe("Sobrou");
  });

  it("zero e sem apuração não fingem diferença", () => {
    expect(differenceView(0n)).toMatchObject({ symbol: "", tone: "neutral", words: "Sem diferença" });
    expect(differenceView(null)).toMatchObject({ symbol: "", tone: "neutral", words: "Sem apuração" });
  });
});

describe("permissão de escrita", () => {
  it("usa a permissão efetiva: finance:write via grupo habilita mesmo com roles vazio", () => {
    expect(canWriteFinance({ roles: [], effectivePermissions: ["finance:read", "finance:write"] })).toBe(true);
    expect(canWriteFinance({ roles: ["operator"], effectivePermissions: ["finance:read", "finance:write"] })).toBe(true);
  });

  it("sem finance:write não habilita, mesmo com papel legado de gestão", () => {
    expect(canWriteFinance({ roles: [], effectivePermissions: ["finance:read"] })).toBe(false);
    expect(canWriteFinance({ roles: ["owner", "admin", "manager"], effectivePermissions: ["finance:read"] })).toBe(false);
    expect(canWriteFinance(undefined)).toBe(false);
  });

  it("sem lista de permissões efetivas no payload o padrão é somente leitura", () => {
    expect(canWriteFinance({ roles: ["owner"] })).toBe(false);
    expect(canWriteFinance({ roles: [], effectivePermissions: undefined })).toBe(false);
    expect(canWriteFinance({ roles: [], effectivePermissions: null })).toBe(false);
  });
});

describe("erros de domínio", () => {
  it("traduz os códigos do backend e nunca mostra só o número do status", () => {
    expect(writeErrorMessage({ code: "CASH_SESSION_ALREADY_OPEN" })).toMatch(/Já existe um caixa aberto/);
    expect(writeErrorMessage({ code: "CASH_POINT_COMPANY_REQUIRED" })).toMatch(/vinculado a uma empresa/);
    expect(writeErrorMessage({ code: "CASH_SESSION_ALREADY_CLOSED" })).toMatch(/já foi fechada/);
    expect(writeErrorMessage({ code: "IDEMPOTENCY_CONFLICT" })).toMatch(/Recarregue/);
    expect(writeErrorMessage({ code: "PERMISSION_DENIED" })).toMatch(/finance:write/);
    expect(writeErrorMessage({ code: "OFFLINE" })).toMatch(/Sem conexão/);
    expect(writeErrorMessage({ status: 500 })).toMatch(/Não foi possível/);
  });

  it("409 com pedido de aprovação só é sucesso parcial quando o corpo traz código e id", () => {
    // Contrato real de cash_session_http.go: approval_id no topo e a sessão
    // (com a diferença) em details.
    expect(cashCloseApproval({
      status: 409,
      code: "CASH_TOLERANCE_EXCEEDED",
      approvalId: "a-9",
      details: { difference_amount_cents: -1950 },
    })).toEqual({ approvalId: "a-9", differenceCents: -1950n });

    // Mesmo código sem id: não há como provar que o pedido foi criado, então
    // continua erro — a tela não adivinha.
    expect(cashCloseApproval({ status: 409, code: "CASH_TOLERANCE_EXCEEDED" })).toBeNull();
    expect(cashCloseApproval({ status: 409, code: "CONFLICT", approvalId: "a-9" })).toBeNull();
    expect(cashCloseApproval({ status: 403, code: "CASH_SESSION_NOT_OPENER" })).toBeNull();
    expect(cashCloseApproval(null)).toBeNull();
  });
});

describe("idempotência", () => {
  it("gera chaves distintas por tentativa", () => {
    const first = newIdempotencyKey();
    const second = newIdempotencyKey();
    expect(first).toMatch(/^[0-9a-f-]{16,}$/i);
    expect(first).not.toBe(second);
  });
});
