import { createRequire } from "node:module";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

const { createAuthSession, restoreSession, REFRESH_TOKEN_KEY } = createRequire(import.meta.url)("../../auth-session.js");
const peers = [];
const messages = [];
const storage = () => {
  const data = new Map();
  return {
    getItem: (key) => data.get(key),
    setItem: (key, value) => data.set(key, value),
    removeItem: (key) => data.delete(key),
  };
};
const pair = (id, companyId = "empresa-a") => ({
  accessToken: "access-" + id, refreshToken: "refresh-" + id,
  accessTokenExpiresIn: 600, user: { companyId },
});
const race = () => Object.assign(new Error("corrida"), { status: 409, code: "REFRESH_RACE" });

function tab(refresh, saved) {
  const login = vi.fn().mockResolvedValue(pair("login"));
  const logout = vi.fn();
  const expired = vi.fn();
  const sessionStorage = storage();
  if (saved) sessionStorage.setItem(REFRESH_TOKEN_KEY, saved);
  const session = createAuthSession({
    storage: sessionStorage, clientAPI: { refresh, login, logout }, onSessionExpired: expired,
  });
  return { session, refresh, logout, expired, sessionStorage };
}

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal("BroadcastChannel", class {
    constructor(name) {
      this.name = name;
      peers.push(this);
    }
    postMessage(data) {
      messages.push(data.type);
      for (const peer of peers) {
        if (peer !== this && peer.name === this.name) {
          Promise.resolve().then(() => peer.onmessage?.({ data: structuredClone(data) }));
        }
      }
    }
  });
});

afterEach(() => {
  peers.length = 0;
  messages.length = 0;
  localStorage.clear();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

test("adota o par vencedor e deixa a próxima renovação preventiva para a vencedora", async () => {
  const a = tab(vi.fn().mockResolvedValueOnce(pair("a")).mockResolvedValueOnce(pair("nova")), "inicial");
  const b = tab(vi.fn(), "inicial");
  await a.session.refreshNow();
  expect(b.session.getAccessToken()).toBe("access-a");
  expect(b.sessionStorage.getItem(REFRESH_TOKEN_KEY)).toBe("refresh-a");
  await vi.advanceTimersByTimeAsync(480_000);
  expect(b.session.getAccessToken()).toBe("access-nova");
  expect(b.refresh).toHaveBeenCalledTimes(0);
});

test("409 aguarda a rotação e tenta a troca solicitada uma vez com o novo token", async () => {
  const a = tab(vi.fn().mockResolvedValue(pair("vencedor")), "inicial");
  const b = tab(vi.fn().mockRejectedValueOnce(race()).mockResolvedValueOnce(pair("troca", "empresa-b")), "inicial");
  const switching = b.session.switchCompany("empresa-b");
  await vi.advanceTimersByTimeAsync(1);
  expect(b.refresh).toHaveBeenCalledTimes(1);
  await a.session.refreshNow();
  await switching;
  expect(b.refresh.mock.calls.map(([token, company]) => [token, company])).toEqual([
    ["inicial", "empresa-b"], ["refresh-vencedor", "empresa-b"],
  ]);
  expect(b.session.currentUser().companyId).toBe("empresa-b");
  expect(b.expired).toHaveBeenCalledTimes(0);
});

test("409 sem mensagem encerra uma vez e não revoga nem reenvia", async () => {
  const b = tab(vi.fn().mockRejectedValue(race()), "inicial");
  const outcome = b.session.refreshNow().catch((error) => error);
  await vi.advanceTimersByTimeAsync(3000);
  expect(await outcome).toMatchObject({ message: "Sessão expirada. Entre novamente." });
  await vi.advanceTimersByTimeAsync(30_000);
  expect(b.refresh).toHaveBeenCalledTimes(1);
  expect(b.expired).toHaveBeenCalledTimes(1);
  expect(b.session.hasRefreshToken()).toBe(false);
  expect(b.logout).toHaveBeenCalledTimes(0);
});

test("replica login e saída sem gravar ou registrar tokens", async () => {
  const write = vi.spyOn(Storage.prototype, "setItem");
  const logs = ["log", "info", "warn", "error", "debug"].map((level) => vi.spyOn(console, level));
  const a = tab(vi.fn().mockResolvedValue(pair("nova")));
  const b = tab(vi.fn());
  await a.session.login();
  expect(b.session.getAccessToken()).toBe("access-login");
  await a.session.refreshNow();
  expect(b.session.getAccessToken()).toBe("access-nova");
  await a.session.logout();
  expect(b.session.hasRefreshToken()).toBe(false);
  expect(b.logout).toHaveBeenCalledTimes(0);
  expect(b.session.peerLogoutNotice("pt-BR")).toBe("Sessão encerrada em outra aba");
  expect(write.mock.calls).toEqual([["amparius.auth.session.v1.signal", expect.stringMatching(/^logout:/)]]);
  for (const log of logs) expect(log).toHaveBeenCalledTimes(0);
});

test("fallback usa um marcador sem credenciais e encerra a outra aba", async () => {
  vi.stubGlobal("BroadcastChannel", undefined);
  const a = tab(vi.fn());
  const b = tab(vi.fn(), "inicial");
  await a.session.login();
  const key = "amparius.auth.session.v1.signal";
  expect(localStorage.length).toBe(1);
  expect(localStorage.getItem(key)).toMatch(/^login:[a-f\d]+$/);
  await a.session.logout();
  const newValue = localStorage.getItem(key);
  expect(newValue).toMatch(/^logout:[a-f\d]+$/);
  window.dispatchEvent(new StorageEvent("storage", { key, newValue, storageArea: localStorage }));
  expect(b.session.hasRefreshToken()).toBe(false);
  expect(b.logout).toHaveBeenCalledTimes(0);
});

test("409 na renovacao comum reaproveita a sessao sem outro POST", async () => {
  const a = tab(vi.fn().mockResolvedValue(pair("vencedor")), "inicial");
  const b = tab(vi.fn().mockRejectedValue(race()), "inicial");
  const outcome = b.session.refreshNow();
  await vi.advanceTimersByTimeAsync(1);
  await a.session.refreshNow();
  await expect(outcome).resolves.toMatchObject(pair("vencedor", "empresa-a"));
  expect(b.refresh).toHaveBeenCalledTimes(1);
});

test("duas corridas seguidas limitam a troca explicita a dois POSTs", async () => {
  const a = tab(vi.fn().mockResolvedValueOnce(pair("primeiro")).mockResolvedValueOnce(pair("segundo")), "inicial");
  const b = tab(vi.fn().mockRejectedValue(race()), "inicial");
  const outcome = b.session.switchCompany("empresa-b").catch((error) => error);
  await vi.advanceTimersByTimeAsync(1);
  await a.session.refreshNow();
  await vi.advanceTimersByTimeAsync(1);
  await a.session.refreshNow();
  expect(await outcome).toMatchObject({ code: "TENANT_MISMATCH" });
  expect(b.refresh).toHaveBeenCalledTimes(2);
  expect(b.session.getAccessToken()).toBe("access-segundo");
});

test("duas abas novas convergem com a aba autenticada, sem refresh próprio", async () => {
  const a = tab(vi.fn());
  await a.session.login();
  const b = tab(vi.fn());
  const c = tab(vi.fn());
  await expect(Promise.all([restoreSession(b.session), restoreSession(c.session)]))
    .resolves.toEqual(["authenticated", "authenticated"]);
  for (const peer of [b, c]) {
    expect(peer.session.getAccessToken()).toBe("access-login");
    expect(peer.session.currentUser().companyId).toBe("empresa-a");
    expect(peer.sessionStorage.getItem(REFRESH_TOKEN_KEY)).toBe("refresh-login");
    expect(peer.refresh).not.toHaveBeenCalled();
  }
  expect(messages.filter((type) => type === "session-request")).toHaveLength(2);
  expect(localStorage.length).toBe(0);
});

test("sem par, o boot volta ao login em 300 ms e nunca repete o pedido", async () => {
  const { session } = tab(vi.fn());
  const outcome = vi.fn();
  const restoring = restoreSession(session).then(outcome);
  await vi.advanceTimersByTimeAsync(299);
  expect(outcome).not.toHaveBeenCalled();
  await vi.advanceTimersByTimeAsync(1);
  expect(outcome).toHaveBeenCalledWith("anonymous");
  await restoring;
  await expect(restoreSession(session)).resolves.toBe("anonymous");
  await vi.advanceTimersByTimeAsync(3000);
  expect(messages).toEqual(["session-request"]);
});
