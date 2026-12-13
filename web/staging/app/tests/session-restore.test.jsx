// Qr8O3EIX: restauração da sessão no boot do SPA (F5 com refreshToken).
// Usa a sessão REAL de web/staging/auth-session.js; só o clientAPI é falso.
// T1–T4 e T7 do plano; T5/T6 (montagem real do app.js) ficam em
// app-boot-restore.test.jsx.
import { expect, it, vi } from "vitest";
import "../../auth-session.js";
const { restoreSession } = window.AmpariusAuthSession;

const KEY = "amparius.auth.refreshToken";

function fakeStorage(seed) {
  const data = new Map(seed ? [[KEY, seed]] : []);
  return {
    getItem: (key) => (data.has(key) ? data.get(key) : null),
    setItem: (key, value) => data.set(key, value),
    removeItem: (key) => data.delete(key),
  };
}

function fakeClientAPI(overrides = {}) {
  return {
    login: vi.fn(async (email) => ({
      accessToken: "ta",
      accessTokenExpiresIn: 600,
      refreshToken: "ra",
      user: { id: email, companyId: "ca" },
    })),
    refresh: vi.fn(async () => ({
      accessToken: "ta2",
      accessTokenExpiresIn: 600,
      refreshToken: "ra2",
      user: { id: "a", companyId: "ca" },
    })),
    logout: vi.fn(async () => ({})),
    ...overrides,
  };
}

function makeSession({ storage = fakeStorage(), clientAPI = fakeClientAPI() } = {}) {
  return window.AmpariusAuthSession.createAuthSession({ clientAPI, storage, now: () => 0 });
}

it("T1: refreshToken no storage e sem accessToken renova em silêncio", async () => {
  const storage = fakeStorage("ra");
  const clientAPI = fakeClientAPI();
  const session = makeSession({ storage, clientAPI });

  await expect(restoreSession(session)).resolves.toBe("authenticated");

  expect(clientAPI.refresh).toHaveBeenCalledTimes(1);
  expect(clientAPI.refresh.mock.calls[0][0]).toBe("ra");
  expect(session.getAccessToken()).toBe("ta2");
  expect(storage.getItem(KEY)).toBe("ra2");
  expect(session.currentUser().companyId).toBe("ca");
});

it("T2: sem refreshToken não chama a rede e segue anônimo", async () => {
  const clientAPI = fakeClientAPI();
  const session = makeSession({ clientAPI });

  await expect(restoreSession(session)).resolves.toBe("anonymous");
  expect(clientAPI.refresh).not.toHaveBeenCalled();
});

it("T3: sessão já autenticada não dispara renovação extra", async () => {
  const clientAPI = fakeClientAPI();
  const session = makeSession({ clientAPI });
  await session.login("a@b.test", "senha");

  await expect(restoreSession(session)).resolves.toBe("authenticated");
  expect(clientAPI.refresh).not.toHaveBeenCalled();
});

for (const code of ["REFRESH_INVALID", "REFRESH_REUSE_DETECTED"]) {
  it(`T4: ${code} no boot encerra a sessão e limpa o token`, async () => {
    const storage = fakeStorage("ra");
    const reasons = [];
    const clientAPI = fakeClientAPI({
      refresh: vi.fn(async () => {
        throw Object.assign(new Error(code), { code, status: 401 });
      }),
    });
    const session = makeSession({ storage, clientAPI });
    session.setOnSessionExpired((reason) => reasons.push(reason));

    await expect(restoreSession(session)).resolves.toBe("expired");
    expect(reasons).toEqual([code]);
    expect(session.isAuthenticated()).toBe(false);
    expect(session.getAccessToken()).toBeNull();
    expect(storage.getItem(KEY)).toBeNull();
  });
}

it("T4b: falha de rede no boot não desloga nem limpa o token", async () => {
  const storage = fakeStorage("ra");
  const reasons = [];
  const clientAPI = fakeClientAPI({
    refresh: vi.fn(async () => {
      throw Object.assign(new Error("sem rede"), { code: "OFFLINE", status: 0 });
    }),
  });
  const session = makeSession({ storage, clientAPI });
  session.setOnSessionExpired((reason) => reasons.push(reason));

  await expect(restoreSession(session)).resolves.toBe("offline");
  expect(reasons).toEqual([]);
  expect(storage.getItem(KEY)).toBe("ra");
  expect(session.getAccessToken()).toBeNull();
});

it("T7: restauração em voo não encerra nem aplica na sessão de B", async () => {
  const storage = fakeStorage("ra");
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  const reasons = [];
  const clientAPI = fakeClientAPI({
    login: vi.fn(async (email) => ({
      accessToken: email === "a" ? "ta" : "tb",
      accessTokenExpiresIn: 600,
      refreshToken: email === "a" ? "ra" : "rb",
      user: { id: email, companyId: email === "a" ? "ca" : "cb" },
    })),
    refresh: vi.fn(async () => {
      await gate;
      throw Object.assign(new Error("refresh inválido"), { code: "REFRESH_INVALID", status: 401 });
    }),
  });
  const session = makeSession({ storage, clientAPI });
  session.setOnSessionExpired((reason) => reasons.push(reason));

  const restoring = restoreSession(session); // refresh de A preso no gate
  await session.logout();
  await session.login("b", "senha"); // B assume a mesma aba
  release();

  await expect(restoring).resolves.toBe("anonymous");
  expect(reasons).toEqual([]);
  expect(session.getAccessToken()).toBe("tb");
  expect(storage.getItem(KEY)).toBe("rb");
  expect(session.currentUser().id).toBe("b");
});
