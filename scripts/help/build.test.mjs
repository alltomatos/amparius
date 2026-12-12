import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { checkIncrement, generate } from './build.mjs';

const app = 'erp-web';
const screenId = 'erp.login';
const helpId = 'erp-login';
const path = helpId + '.md';
const source = readFileSync(new URL('../../docs/userguide/' + path, import.meta.url), 'utf8').replaceAll('\r\n', '\n')
  .replace(/^related:.*$/m, 'related: []').replace(/## Telas relacionadas[\s\S]*/, '## Telas relacionadas\n\nNão se aplica.\n');
const row = { app, screenId, helpId, kind: 'screen', status: 'published' };
const register = rows => 'export const screens = ' + JSON.stringify(rows) + ';';
function fixture() {
  return {
    manifest: { schemaVersion: 1, entries: [{ ...row }], legacyDebt: [] },
    files: new Map([[path, source]]),
    registries: { 'control-plane': 'window.AMPARIUS_CP_SCREENS = [];', [app]: register([row]) },
    indexVersion: 1,
    today: '2026-12-04',
  };
}

const edit = (input, before, after) => input.files.set(path, source.replace(before, after));
const planned = (input, deadline) => input.manifest.entries.push({
  ...row, helpId: 'erp-next', screenId: 'erp.next', status: 'planned', deadline,
});
const cases = {
  FRONTMATTER_INVALID: input => edit(input, 'help_id: erp-login', 'help_id: erp-drift'),
  SECTIONS_INVALID: input => edit(input, '## Permissões', '## Outro'),
  MANIFEST_INVALID: input => planned(input, undefined),
  MISSING_PAGE: input => input.files.delete(path),
  ORPHAN_PAGE: input => {
    input.manifest.entries = [];
    input.registries[app] = register([]);
  },
  PLANNED_EXPIRED: input => planned(input, '2026-12-03'),
  SCREEN_COLLISION: input => input.manifest.entries.push({ ...row, helpId: 'erp-other' }),
  RELATED_INVALID: input => edit(input, 'related: []', 'related: [erp-login]'),
  REGISTRY_DRIFT: input => input.registries[app] = register([{ ...row, kind: 'modal' }]),
  MANIFEST_INCOMPLETE: input => input.registries[app] = register([row, { ...row, screenId: 'erp.other' }]),
  FISCAL_VALUE: input => edit(input, 'Não se aplica.', 'CFOP: 0000'),
  PII: input => edit(input, 'Não se aplica.', '000.000.000-00'),
  INDEX_STALE: input => input.indexVersion = 0,
  LOCALE_INCOMPLETE: input => {
    input.manifest.entries[0].status = 'retired';
    input.registries[app] = register([]);
    input.files.set(path, source.replace('status: published', 'status: draft'));
    input.files.set('es-419/' + path, source.replace('locale: pt-BR', 'locale: es-419').replace('status: published', 'status: retired'));
  },
  INDEX_BUDGET: input => {
    for (let i = 0; i < 220; i++) {
      const entry = { ...row, app: 'desktop', helpId: 'desktop-tela-' + i, screenId: 'CL-' + i };
      input.manifest.entries.push(entry);
      input.files.set(entry.helpId + '.md', source.replace('help_id: erp-login', 'help_id: ' + entry.helpId)
        .replace('app: erp-web', 'app: desktop').replace('screen_id: erp.login', 'screen_id: ' + entry.screenId));
    }
  },
};
for (const [code, mutate] of Object.entries(cases)) {
  test('HELP_' + code, () => {
    const input = fixture();
    mutate(input);
    assert.throws(() => generate(input), new RegExp('^Error: HELP_' + code + ':'));
  });
}

test('artefatos determinísticos e índice sem corpo', () => {
  const output = generate(fixture());
  assert.deepEqual(output, generate(fixture()));
  const index = JSON.parse(output.get('index.json'));
  assert.deepEqual(index.screens, { [screenId]: [helpId] });
  assert.deepEqual(index.locales, ['pt-BR']);
  assert.equal(index.pages[0].helpId, helpId);
  assert.match(index.pages[0].sha256, /^[a-f0-9]{64}$/);
  assert.equal(index.pages[0].sections, undefined);
  assert.equal(JSON.parse(output.get('pages/erp-login.pt-BR.json')).sections.length, 8);
});

test('HELP_INDEX_STALE exige incremento da pagina e do indice', () => {
  const sourceVersion = Number(source.match(/^version: (\d+)$/m)[1]);
  const edited = source.replace('MFA_REQUIRED', 'MFA_UPDATED');
  const bumped = edited.replace(/^version: \d+$/m, `version: ${sourceVersion + 1}`);
  assert.throws(() => checkIncrement(path, source, bumped, 1, 1), /HELP_INDEX_STALE/);
  assert.throws(() => checkIncrement(path, source, edited, 1, 2), /HELP_INDEX_STALE/);
  assert.doesNotThrow(() => checkIncrement(path, source, bumped, 1, 2));
});
