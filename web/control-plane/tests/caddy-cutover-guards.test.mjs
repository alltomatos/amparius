import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

const script = new URL("../../../deploy/staging/scripts/caddy-cutover.sh", import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, "$1");
const repoCaddy = new URL("../../../deploy/staging/Caddyfile", import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, "$1");
const NL = String.fromCharCode(10);
const have = spawnSync("bash", ["-c", "command -v sha256sum sed"]).status === 0;
const sha = (b) => createHash("sha256").update(b).digest("hex");
const wsl = spawnSync("bash", ["-c", "grep -qi microsoft /proc/version"]).status === 0;
const toPosix = (p) => p.replaceAll(String.fromCharCode(92), "/").replace(/^([A-Za-z]):/, (_, d) => (wsl ? `/mnt/${d.toLowerCase()}` : `/${d.toLowerCase()}`));

function run(mode, { ss, activeText = "ativo\n", wrongRendered = false, afterApply = false, previousText = null, samePort = false, health = "stranger", buildCommit = "" } = {}) {
  const d = mkdtempSync(join(tmpdir(), "cut-"));
  const active = join(d, "active"), prev = join(d, "prev"), stub = join(d, "ss.sh"), rs = join(d, "restart.log"), hs = join(d, "health.sh");
  writeFileSync(active, afterApply ? "trocado" + NL : activeText);
  if (afterApply || previousText !== null) writeFileSync(prev, previousText ?? "ativo" + NL);
  writeFileSync(stub, `#!/bin/sh\ncat <<'SSEOF'\n${ss}\nSSEOF\n`);
  const cenario = {
    api: { healthz: '{"status":"ok"}', readyz: '{"status":"ready","checks":{"object_storage":{"status":"ok"},"postgres":{"status":"ok"},"rabbitmq":{"status":"ok"},"redis":{"status":"ok"}}}', hzExit: 0, rzExit: 0 },
    pretty: { healthz: ["{", "  \"status\": \"ok\"", "}"].join(NL), readyz: ["{", "  \"status\": \"ready\",", "  \"checks\": {\"postgres\": 1, \"redis\": 1, \"rabbitmq\": 1, \"object_storage\": 1}", "}"].join(NL), hzExit: 0, rzExit: 0 },
    unknown: { healthz: '{"status":"ok"}', readyz: '{"status":"ready","checks":{"postgres":1,"redis":1,"rabbitmq":1,"object_storage":1}}', hzExit: 0, rzExit: 0 },
    stranger: { healthz: "", readyz: "", hzExit: 7, rzExit: 7 },
    notready: { healthz: '{"status":"ok"}', readyz: '{"status":"not_ready"}', hzExit: 0, rzExit: 22 },
  }[health];
  const version = health === "unknown" ? '{"commit":"unknown"}' : health === "api" || health === "pretty" ? '{"commit":"c92bf2d"}' : "";
  writeFileSync(hs, `#!/bin/sh\ncase "$1" in\n  */version) printf '%s' '${version}'; exit ${version ? 0 : 22};;\n  */healthz) printf '%s' '${cenario.healthz}'; exit ${cenario.hzExit};;\n  */readyz) printf '%s' '${cenario.readyz}'; exit ${cenario.rzExit};;\nesac\nexit 7\n`);
  const next = readFileSync(repoCaddy, "utf8").replaceAll(String.fromCharCode(13, 10), String.fromCharCode(10)); const nextFile = join(d, "Caddyfile"); writeFileSync(nextFile, next);
  const rendered = next.replaceAll("127.0.0.1:18082", "127.0.0.1:18083");
  const env = { ...process.env, NEXT_SRC: toPosix(nextFile), ACTIVE: toPosix(active), PREVIOUS: toPosix(prev),
    CUR_PORT: "18082", NEW_PORT: samePort ? "18082" : "18083", EXPECTED_ACTIVE_SHA: sha("ativo\n"),
    EXPECTED_RENDERED_SHA: wrongRendered ? "0".repeat(64) : sha(samePort ? next : rendered),
    ...(buildCommit ? { EXPECTED_BUILD_COMMIT: buildCommit } : {}), SS_CMD: `sh ${toPosix(stub)}`, RESTART_CMD: `echo restart >> ${toPosix(rs)}`, HEALTH_CMD: `sh ${toPosix(hs)}` };
  const r = spawnSync("bash", [toPosix(script), mode], { env, encoding: "utf8" });
  return { ...r, active: readFileSync(active, "utf8"), restarted: (() => { try { return readFileSync(rs, "utf8"); } catch { return ""; } })() };
}
const L = "LISTEN 0 1024 127.0.0.1:18082 0.0.0.0:*";
const L83 = `${L}\nLISTEN 0 1024 127.0.0.1:18083 0.0.0.0:*`;
const opts = { skip: !have && "bash/sha256sum ausentes" };

test("guardas passam com 18082 ouvindo e 18083 livre", opts, () => { const r = run("check", { ss: L }); assert.equal(r.status, 0, r.stderr); });
test("aborta se 18083 ocupada por processo que nao e a API nova, sem tocar no Caddy", opts, () => {
  const r = run("apply", { ss: L83, health: "stranger" });
  assert.equal(r.status, 2); assert.match(r.stderr, /18083 ocupada/); assert.match(r.stderr, /nao responde como a API nova/); assert.equal(r.active, "ativo\n"); assert.equal(r.restarted, "");
});
test("aceita 18083 ocupada pela API nova (healthz/readyz na porta) e troca o upstream", opts, () => {
  const r = run("apply", { ss: L83, health: "api" });
  assert.equal(r.status, 0, r.stderr); assert.ok(r.active.includes("127.0.0.1:18083")); assert.ok(!r.active.includes("127.0.0.1:18082")); assert.equal(r.restarted, "restart\n");
});
test("aborta se a porta nova responde como API mas nao esta ready", opts, () => {
  const r = run("apply", { ss: L83, health: "notready" });
  assert.equal(r.status, 2); assert.match(r.stderr, /nao esta pronta/); assert.equal(r.active, "ativo\n"); assert.equal(r.restarted, "");
});
test("aborta se hash do ativo diverge, sem tocar no Caddy", opts, () => {
  const r = run("apply", { ss: L, activeText: "editado\n" });
  assert.equal(r.status, 2); assert.match(r.stderr, /hash do Caddyfile ativo/); assert.equal(r.restarted, "");
});
test("aborta se hash renderizado diverge", opts, () => {
  const r = run("apply", { ss: L, wrongRendered: true });
  assert.equal(r.status, 2); assert.match(r.stderr, /renderizado diverge/); assert.equal(r.active, "ativo\n");
});
test("aborta se porta vigente nao escuta", opts, () => assert.equal(run("check", { ss: "LISTEN 0 1024 127.0.0.1:18081 0.0.0.0:*" }).status, 2));
test("apply troca a porta e reinicia a borda", opts, () => {
  const r = run("apply", { ss: L });
  assert.equal(r.status, 0); assert.ok(r.active.includes("127.0.0.1:18083")); assert.ok(!r.active.includes("127.0.0.1:18082")); assert.equal(r.restarted, "restart\n");
});

test("rollback restaura o previous sobre o ativo e reinicia a borda", opts, () => {
  const r = run("apply", { ss: L });
  assert.equal(r.status, 0);
  const r2 = run("rollback", { ss: L, afterApply: true });
  assert.equal(r2.status, 0); assert.equal(r2.active, "ativo\n"); assert.equal(r2.restarted, "restart\n");
});
test("rollback aborta se previous diverge do hash esperado", opts, () => {
  const r = run("rollback", { ss: L, previousText: "outro\n" });
  assert.equal(r.status, 2); assert.match(r.stderr, /previous diverge/); assert.equal(r.restarted, "");
});
test("ensaio com mesma porta (18082 -> 18082) passa nas guardas", opts, () => {
  const r = run("check", { ss: L, samePort: true });
  assert.equal(r.status, 0, r.stderr);
});

test("check com 18083 ocupada pela API saudavel passa (cenario do C2)", opts, () => {
  const r = run("check", { ss: L83, health: "api" });
  assert.equal(r.status, 0, r.stderr);
});
test("apply com 18083 ocupada pela API e hash do ativo divergente aborta por hash, sem tocar no Caddy", opts, () => {
  const r = run("apply", { ss: L83, health: "api", activeText: "outro"+NL });
  assert.equal(r.status, 2); assert.match(r.stderr, /hash do Caddyfile ativo diverge/); assert.equal(r.active, "outro"+NL); assert.equal(r.restarted, "");
});
test("probe tolera JSON indentado (P3)", opts, () => {
  const r = run("check", { ss: L83, health: "pretty" });
  assert.equal(r.status, 0, r.stderr);
});
test("EXPECTED_BUILD_COMMIT igual ao /version passa (P2)", opts, () => {
  const r = run("check", { ss: L83, health: "api", buildCommit: "c92bf2d" });
  assert.equal(r.status, 0, r.stderr);
});
test("EXPECTED_BUILD_COMMIT diferente do /version aborta sem tocar no Caddy (P2)", opts, () => {
  const r = run("apply", { ss: L83, health: "api", buildCommit: "deadbee" });
  assert.equal(r.status, 2); assert.match(r.stderr, /commit diferente de deadbee/); assert.equal(r.active, "ativo"+NL); assert.equal(r.restarted, "");
});
test("EXPECTED_BUILD_COMMIT com API sem /version aborta (P2)", opts, () => {
  const r = run("check", { ss: L83, health: "notready", buildCommit: "c92bf2d" });
  assert.equal(r.status, 2);
});

test("EXPECTED_BUILD_COMMIT com build sem BUILD_COMMIT (unknown) aborta com mensagem clara", opts, () => {
  const r = run("check", { ss: L83, health: "unknown", buildCommit: "c92bf2d" });
  assert.equal(r.status, 2); assert.match(r.stderr, /sem --build-arg BUILD_COMMIT/);
});
