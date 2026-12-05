import { createHash } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { gzipSync } from 'node:zlib';

const root = fileURLToPath(new URL('../../', import.meta.url));
const guide = 'docs/userguide';
const manifestPath = 'docs/design/help-coverage.json';
const versionPath = guide + '/index-version.txt';
const apps = ['control-plane', 'erp-web', 'desktop'];
const locales = ['pt-BR', 'pt-PT', 'es-419'];
const kinds = ['screen', 'modal', 'state', 'flow'];
const modules = ['finance', 'funeral', 'catalog', 'inventory', 'identity', 'control-plane', 'platform'];
const registryPaths = {
  'control-plane': 'web/control-plane/screens.js',
  'erp-web': 'web/staging/app/src/screens.js',
};
const headings = ['Propósito', 'Quando usar', 'Campos', 'Ações', 'Estados', 'Erros', 'Permissões', 'Telas relacionadas'];
const sectionIds = ['proposito', 'quando-usar', 'campos', 'acoes', 'estados', 'erros', 'permissoes', 'telas-relacionadas'];
const slug = /^[a-z0-9]+(?:-[a-z0-9]+)+$/;
const validId = value => typeof value === 'string' && value.length >= 3 && value.length <= 80 && slug.test(value);
const validDate = value => typeof value === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(value)
  && Number.isFinite(Date.parse(value)) && new Date(value).toISOString().slice(0, 10) === value;
const validScreen = (value, kind) => kind === 'flow' ? value === null : typeof value === 'string' && /^[\w]+(?:[.-][\w]+)+$/.test(value);
const fail = (code, location) => { throw new Error(`HELP_${code}: ${location}`); };
const sha = value => createHash('sha256').update(value).digest('hex');
const sorted = value => Array.isArray(value) ? value.map(sorted)
  : value && typeof value === 'object' ? Object.fromEntries(Object.keys(value).sort().map(key => [key, sorted(value[key])])) : value;
const json = value => JSON.stringify(sorted(value)) + '\n';
const normalize = text => text.replaceAll('\r\n', '\n');

function frontmatter(text, path) {
  const match = /^---\n([\s\S]*?)\n---\n([\s\S]*)$/.exec(normalize(text));
  if (!match) fail('FRONTMATTER_INVALID', path);
  const fields = Object.create(null);
  for (const line of match[1].split('\n')) {
    const field = /^([a-z_]+):[ \t]+(.+)$/.exec(line);
    if (!field || Object.hasOwn(fields, field[1])) fail('FRONTMATTER_INVALID', path);
    const [, key, raw] = field;
    const value = raw.replace(/\s+#.*$/, '').trim();
    if (['keywords', 'related'].includes(key)) {
      if (!/^\[[^\[\]]*\]$/.test(value)) fail('FRONTMATTER_INVALID', path);
      fields[key] = value === '[]' ? [] : value.slice(1, -1).split(',').map(item => item.trim());
    } else {
      fields[key] = key === 'version' && /^\d+$/.test(value) ? Number(value) : value === 'null' ? null : value;
    }
  }
  return [fields, match[2]];
}

function lint(text, path) {
  const plain = text.replaceAll('00.000.000/0001-00', '');
  if (/\b(?:\d{3}\.?\d{3}\.?\d{3}-?\d{2}|\d{2}\.?\d{3}\.?\d{3}\/?\d{4}-?\d{2})\b|[\w.+-]+@[\w.-]+\.[a-z]{2,}|(?:\(\d{2}\)\s*|\b\d{2}[ -])?\b\d{4,5}[- ]\d{4}\b|\(\d{2}\)\s*\d{8,9}\b/i.test(plain)) fail('PII', path);
  if (/\b\d+(?:[.,]\d+)?\s*%|(?:al[ií]quota|CST|cClassTrib|NCM|CFOP|c[oó]digo de servi[çc]o)[\s`*:=–—-]*(?:de\s+)?[\s`*]*\d/i.test(text)) fail('FISCAL_VALUE', path);
}

function spans(text, path, links) {
  const tokens = /(\*\*[^*\n]+\*\*|`[^`\n]+`|\[[^\]\n]+\]\([^)\n]+\))/g;
  return text.split(tokens).filter(Boolean).map(part => {
    if (part.startsWith('**') && part.endsWith('**')) return { t: 'strong', v: part.slice(2, -2) };
    if (part.startsWith('`') && part.endsWith('`')) return { t: 'code', v: part.slice(1, -1) };
    const link = /^\[([^\]]+)\]\(([^)]+)\)$/.exec(part);
    if (link) {
      const id = link[2].replace(/\.md$/, '');
      if (!validId(id)) fail('RELATED_INVALID', path);
      links.add(id);
      return { t: 'link', v: link[1], href: id };
    }
    if (/\*[^*]+\*|\[[^\]]+\]\[|~~|!\[|<(?:[a-z/!?])/i.test(part)) fail('SECTIONS_INVALID', path);
    return { t: 'text', v: part };
  });
}

function blocks(text, path, links) {
  const inline = value => spans(value, path, links);
  const result = [];
  for (const block of text.split(/\n[ \t]*\n/)) {
    const lines = block.split('\n');
    if (lines[0].startsWith('|')) {
      const cells = line => line.trim().slice(1, -1).split('|').map(cell => cell.trim());
      const columns = cells(lines[0]);
      if (lines.length < 2 || !lines.every(line => /^\|.*\|$/.test(line.trim()) && cells(line).length === columns.length)
          || !cells(lines[1]).every(cell => /^:?-{3,}:?$/.test(cell))) fail('SECTIONS_INVALID', path);
      result.push({ type: 'table', columns: columns.map(inline), rows: lines.slice(2).map(line => cells(line).map(inline)) });
    } else if (/^(?:[-*+] |\d+\. )/.test(lines[0])) {
      const ordered = /^\d/.test(lines[0]);
      const marker = ordered ? /^\d+\. / : /^[-*+] /;
      const items = [];
      for (const line of lines) {
        if (marker.test(line)) items.push(line.replace(marker, ''));
        else if (/^\s+\S/.test(line)) items[items.length - 1] += ' ' + line.trim();
        else fail('SECTIONS_INVALID', path);
      }
      result.push({ type: 'list', ordered, items: items.map(inline) });
    } else if (lines[0].startsWith('> **Atenção:**') && lines.every(line => line.startsWith('>'))) {
      result.push({ type: 'callout', tone: 'warning', blocks: blocks(lines.map(line => line.replace(/^> ?/, '')).join('\n'), path, links) });
    } else {
      if (lines.some(line => /^(?:#|>|\x60{3}|~~~| {4}|---$)/.test(line))) fail('SECTIONS_INVALID', path);
      result.push({ type: 'paragraph', spans: inline(lines.map(line => line.trim()).join(' ')) });
    }
  }
  return result;
}

function registry(text, app) {
  const prefix = app === 'control-plane' ? 'window.AMPARIUS_CP_SCREENS = ' : 'export const screens = ';
  const source = normalize(text).trim();
  if (!source.startsWith(prefix) || !source.endsWith(';')) fail('REGISTRY_DRIFT', app);
  try {
    const rows = JSON.parse(source.slice(prefix.length, -1));
    if (!Array.isArray(rows)) throw new Error();
    return rows;
  } catch {
    fail('REGISTRY_DRIFT', app);
  }
}

export function generate({ manifest, files, registries, indexVersion, today }) {
  if (!Number.isSafeInteger(indexVersion) || indexVersion < 1) fail('INDEX_STALE', versionPath);
  if (manifest.schemaVersion !== 1 || !Array.isArray(manifest.entries) || !Array.isArray(manifest.legacyDebt)) fail('MANIFEST_INVALID', manifestPath);
  const entries = new Map();
  const screenIds = new Set();
  function deadline(value, location) {
    if (!validDate(value)) fail('MANIFEST_INVALID', location);
    if (value < today) fail('PLANNED_EXPIRED', location);
  }
  for (const row of manifest.entries) {
    const { app, screenId, helpId, kind, status } = row;
    if (!apps.includes(app) || !kinds.includes(kind) || !validScreen(screenId, kind)
        || !validId(helpId) || entries.has(helpId) || !['published', 'partial', 'planned', 'retired'].includes(status)) fail('MANIFEST_INVALID', manifestPath);
    if (screenId !== null && screenIds.has(screenId)) fail('SCREEN_COLLISION', screenId);
    if (screenId !== null) screenIds.add(screenId);
    if (status === 'planned') deadline(row.deadline, helpId);
    entries.set(helpId, row);
  }
  const debt = new Set();
  for (const { file, deadline: due } of manifest.legacyDebt) {
    if (!/^[a-z0-9-]+\.md$/.test(file) || file === 'README.md' || debt.has(file) || !files.has(file)
        || normalize(files.get(file)).startsWith('---\n')) fail('MANIFEST_INVALID', manifestPath);
    deadline(due, file);
    debt.add(file);
  }
  for (const app of Object.keys(registryPaths)) {
    const expected = new Map([...entries.values()].filter(row => row.app === app && row.screenId !== null
      && !['planned', 'retired'].includes(row.status)).map(row => [row.screenId, row]));
    for (const row of registry(registries[app], app)) {
      if (!row || typeof row !== 'object') fail('REGISTRY_DRIFT', app);
      const { screenId, helpId, kind } = row;
      const entry = expected.get(screenId);
      if (!entry) {
        if ([...entries.values()].some(candidate => candidate.screenId === screenId)) fail('REGISTRY_DRIFT', app);
        fail('MANIFEST_INCOMPLETE', app);
      }
      if (helpId !== entry.helpId || kind !== entry.kind) fail('REGISTRY_DRIFT', screenId);
      expected.delete(screenId);
    }
    if (expected.size) fail('REGISTRY_DRIFT', app);
  }

  const pages = new Map();
  for (const path of [...files.keys()].sort()) {
    if (path === 'README.md' || debt.has(path)) continue;
    const text = files.get(path);
    const [meta, body] = frontmatter(text, path);
    const { help_id: helpId, title, locale, version, app, module, screen_id: screenId,
      kind, status, updated_at: updatedAt, keywords, related } = meta;
    const file = helpId + '.md';
    if (!validId(helpId) || !locales.includes(locale) || path !== (locale === 'pt-BR' ? file : locale + '/' + file)
        || typeof title !== 'string' || title.length < 3 || title.length > 80 || !Number.isSafeInteger(version) || version < 1
        || !apps.includes(app) || !modules.includes(module) || !kinds.includes(kind) || !validScreen(screenId, kind)
        || !['draft', 'published', 'retired'].includes(status) || !validDate(updatedAt)
        || !Array.isArray(keywords) || keywords.length > 12 || keywords.some(value => !value)
        || !Array.isArray(related) || related.length > 8) fail('FRONTMATTER_INVALID', path);
    const entry = entries.get(helpId);
    if (!entry) fail('ORPHAN_PAGE', path);
    if (entry.app !== app || entry.kind !== kind || entry.screenId !== screenId
        || (status !== 'draft' && (entry.status === 'planned' || (status === 'retired') !== (entry.status === 'retired')))) fail('FRONTMATTER_INVALID', path);
    lint(text, path);
    const parts = body.split(/^## (.+)$/m);
    if (parts[0].trim() || parts.length !== 17) fail('SECTIONS_INVALID', path);
    const links = new Set(related);
    const sections = headings.map((heading, index) => {
      const content = parts[index * 2 + 2].trim();
      if (parts[index * 2 + 1] !== heading || !content) fail('SECTIONS_INVALID', path);
      return { id: sectionIds[index], heading, blocks: blocks(content, path, links) };
    });
    pages.set(helpId + '.' + locale, {
      metadata: { helpId, title, locale, version, app, module, screenId, kind, updatedAt, keywords },
      status, sections, related, links, path,
    });
  }
  for (const page of pages.values()) {
    const { helpId, locale } = page.metadata;
    const canonical = pages.get(helpId + '.pt-BR');
    if (page.status !== 'draft' && locale !== 'pt-BR' && canonical?.status !== page.status) {
      fail('LOCALE_INCOMPLETE', page.path);
    }
  }
  for (const entry of entries.values()) {
    if (entry.status === 'planned') continue;
    const page = pages.get(entry.helpId + '.pt-BR');
    if (!page || page.status === 'draft') fail('MISSING_PAGE', entry.helpId);
  }
  const outputs = new Map();
  const metadata = [];
  const screens = {};
  const published = [...pages.values()].filter(page => page.status === 'published' && page.metadata.locale === 'pt-BR');
  for (const key of [...pages.keys()].sort()) {
    const page = pages.get(key);
    const { helpId, locale, screenId } = page.metadata;
    for (const id of page.links) {
      const target = pages.get(id + '.pt-BR');
      if (!validId(id) || id === helpId || !target || (page.status !== 'draft' && target.status === 'draft')) fail('RELATED_INVALID', page.path);
    }
    if (page.status === 'draft') continue;
    const related = page.related.map(id => ({
      helpId: id, title: (pages.get(id + '.' + locale)?.status === 'published'
        ? pages.get(id + '.' + locale) : pages.get(id + '.pt-BR')).metadata.title,
    }));
    const content = json({ ...page.metadata, indexVersion, retired: page.status === 'retired', sections: page.sections, related });
    outputs.set('pages/' + key + '.json', content);
    if (page.status === 'published') {
      metadata.push({ ...page.metadata, related: page.related, sha256: sha(content) });
      if (screenId && locale === 'pt-BR') screens[screenId] = [helpId];
    }
  }
  const completeLocales = locales.filter(locale => locale === 'pt-BR' || (published.length > 0
    && published.every(page => pages.get(page.metadata.helpId + '.' + locale)?.status === 'published')));
  const index = json({ schemaVersion: 1, indexVersion, defaultLocale: 'pt-BR', locales: completeLocales, screens, pages: metadata });
  if (gzipSync(index).length > 8192) fail('INDEX_BUDGET', 'index.json');
  outputs.set('index.json', index);
  outputs.set('manifest.sha256', [...outputs.keys()].sort().map(path => sha(outputs.get(path)) + '  ' + path + '\n').join(''));
  return outputs;
}

export function readInputs() {
  const read = path => readFileSync(resolve(root, path), 'utf8');
  const files = new Map(readdirSync(resolve(root, guide), { recursive: true, withFileTypes: true })
    .filter(file => file.isFile() && file.name.endsWith('.md'))
    .map(file => {
      const path = resolve(file.parentPath, file.name).slice(resolve(root, guide).length + 1).replaceAll('\\', '/');
      return [path, read(guide + '/' + path)];
    }));
  let manifest;
  try { manifest = JSON.parse(read(manifestPath)); }
  catch { fail('MANIFEST_INVALID', manifestPath); }
  return { manifest, files, indexVersion: Number(read(versionPath).trim()), today: new Date().toISOString().slice(0, 10),
    registries: Object.fromEntries(Object.entries(registryPaths).map(([app, path]) => [app, read(path)])) };
}

function checkVersion(inputs, base) {
  const git = (...args) => execFileSync('git', args, { cwd: root, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] });
  const previous = path => {
    try { return git('show', base + ':' + path); }
    catch { return null; }
  };
  git('rev-parse', '--verify', base + '^{commit}');
  const oldIndex = previous(versionPath);
  if (oldIndex === null) return;
  const changed = git('diff', '--name-only', '--no-renames', base, '--', guide).trim().split('\n');
  for (const path of inputs.files.keys()) {
    if (!inputs.manifest.legacyDebt.some(row => row.file === path) && path !== 'README.md' && previous(guide + '/' + path) === null) changed.push(guide + '/' + path);
  }
  for (const path of new Set(changed)) {
    if (!path.endsWith('.md') || path === guide + '/README.md' || inputs.manifest.legacyDebt.some(row => guide + '/' + row.file === path)) continue;
    const before = previous(path);
    const after = inputs.files.get(path.slice(guide.length + 1));
    checkIncrement(path, before, after, Number(oldIndex.trim()), inputs.indexVersion);
  }
}

export function checkIncrement(path, before, after, oldIndex, newIndex) {
  if (before !== null && after && normalize(before) === normalize(after)) return;
  if (newIndex <= oldIndex) fail('INDEX_STALE', versionPath);
  if (!before || !normalize(before).startsWith('---\n')) return;
  const [oldMeta] = frontmatter(before, path);
  if (oldMeta.status === 'draft') return;
  if (!after || frontmatter(after, path)[0].version <= oldMeta.version) fail('INDEX_STALE', path);
}

function main() {
  const args = process.argv.slice(2);
  if (args.some(arg => arg !== '--check')) fail('USAGE', 'node scripts/help/build.mjs [--check]');
  const inputs = readInputs();
  const output = generate(inputs);
  if (args.includes('--check')) {
    const second = generate(readInputs());
    if (json([...output]) !== json([...second])) fail('INDEX_STALE', 'gerações divergentes');
    checkVersion(inputs, process.env.HELP_BASE_REF || 'HEAD');
  } else {
    const target = resolve(root, 'dist/help');
    rmSync(target, { recursive: true, force: true });
    mkdirSync(resolve(target, 'pages'), { recursive: true });
    for (const [path, content] of output) writeFileSync(resolve(target, path), content);
  }
  console.log(`HELP_OK: ${output.size - 2} páginas, índice ${gzipSync(output.get('index.json')).length} bytes gzip, desktop validado pelo manifesto.`);
}
if (process.argv[1] && pathToFileURL(resolve(process.argv[1])).href === import.meta.url) {
  try { main(); }
  catch (error) { console.error(error.message); process.exitCode = 1; }
}
