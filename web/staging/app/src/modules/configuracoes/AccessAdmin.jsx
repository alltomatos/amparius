import { Language, translator } from "../../i18n.js";
import lifecycle from "./access-lifecycle.pt-BR.json";
import lifecycleEs from "./access-lifecycle.es-419.json";
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import { QueryClientProvider, useQueries, useQuery, useQueryClient } from "@tanstack/preact-query";
import { Icon } from "../../components/icon.jsx";
import { HelpButton } from "../../help.js";
import { Dialog, DialogContent, DialogClose, DialogTitle, DialogTrigger } from "../../components/ui/dialog.jsx";
import { Button } from "../../components/ui/button.jsx";
import { Input } from "../../components/ui/input.jsx";
import { Card, CardContent } from "../../components/ui/card.jsx";
import { getQueryClient } from "../../tenant/query.js";
import { accessError, accessRequest, accessScope } from "./access-api.js";
import { canAccess } from "./access-route.js";

const groupsPath = "/groups";
const part = encodeURIComponent;
const lifecycleLocales = { "es-419": lifecycleEs };

function useLifecycleMessages() {
  const { locale } = useContext(Language);
  return translator(lifecycle, lifecycleLocales[locale]);
}

export default function AccessAdmin({ ctx, activeTab }) {
  const user = ctx.session.currentUser?.();
  const scope = canAccess(user) && accessScope(ctx);
  if (!scope) return <p role="alert">403 — Acesso negado.</p>;
  const key = ["identity.access", scope.tenantId, scope.userId, scope.companyId];
  const model = { ctx, key, scope, can: (permission) => canAccess(user, "identity." + permission) };
  return (
    <QueryClientProvider client={getQueryClient()}>
      <Admin key={JSON.stringify([key, activeTab])} model={model} tab={activeTab} />
    </QueryClientProvider>
  );
}

function requestInScope(model, path, permission, options) {
  const current = accessScope(model.ctx);
  const user = model.ctx.session.currentUser?.();
  if (!current || !canAccess(user) || !canAccess(user, "identity." + permission) ||
      Object.keys(model.scope).some((key) => model.scope[key] !== current[key])) {
    throw Object.assign(new Error("Escopo ou concessão alterados"), { status: 403 });
  }
  return accessRequest(model.ctx, path, options);
}

function permissionFor(path, action) {
  if (path.endsWith("/permissions")) return "group_permission:" + action;
  if (/^\/users\/[^/]+\/groups(?:\/|$)/.test(path)) return "user_group:" + action;
  if (/^\/users(?:[?\/]|$)/.test(path)) return "user:" + action;
  return "group:" + action;
}

function useRead(model, path, enabled = true) {
  return useQuery(readOptions(model, path, enabled));
}

function readOptions(model, path, enabled = true) {
  return {
    queryKey: [...model.key, path],
    queryFn: ({ signal }) => requestInScope(model, path, permissionFor(path, "read"), { signal }),
    enabled,
  };
}

function ReadState({ query, children }) {
  if (query.isError) return <div><p role="alert">{accessError(query.error)}</p>
    <Button type="button" onClick={() => query.refetch()}>Atualizar</Button></div>;
  if (query.isPending) return <p role="status">Carregando…</p>;
  return children(query.data);
}

function WriteForm({ model, path, method, payload, children, label, onSaved, validate, localized = false, destructive = false }) {
  const t = useLifecycleMessages();
  const client = useQueryClient();
  const active = useRef(null);
  const retry = useRef(null);
  const [state, setState] = useState({});
  useEffect(() => () => active.current?.abort(), []);

  async function submit(event) {
    event.preventDefault();
    if (active.current || (state.error?.status === 409 || (state.saved && localized && !children))) return;
    const form = event.currentTarget;
    const data = new FormData(form);
    const invalid = validate?.(data);
    if (invalid) {
      setState({ validation: invalid });
      if (typeof invalid.focus === "function") invalid.focus();
      else form.elements.namedItem(invalid.field)?.focus();
      return;
    }
    const body = payload(data);
    const requestMethod = method;
    const fingerprint = JSON.stringify([path, requestMethod, body]);
    if (retry.current?.fingerprint !== fingerprint) {
      retry.current = { fingerprint, idempotencyKey: crypto.randomUUID() };
    }
    const controller = new AbortController();
    active.current = controller;
    setState({ pending: true });
    try {
      const result = await requestInScope(model, path, permissionFor(path, "write"), {
        method: requestMethod,
        idempotencyKey: retry.current.idempotencyKey,
        body,
        signal: controller.signal,
      });
      if (controller.signal.aborted) return;
      retry.current = null;
      if (form.elements.namedItem("password")) form.reset();
      onSaved?.(result);
      setState({ saved: true });
      await client.invalidateQueries({ queryKey: model.key });
    } catch (error) {
      if (!controller.signal.aborted) {
        setState({ error });
        if (error.code === "VERSION_CONFLICT") await client.invalidateQueries({ queryKey: model.key });
      }
    } finally {
      active.current = null;
    }
  }

  return (
    <form class="grid gap-2" onSubmit={submit} onInput={state.validation ? () => setState({}) : undefined}>
      <fieldset class="grid gap-2" disabled={state.pending || state.error?.status === 409}>
        {children}
        <Button type="submit" variant={destructive ? "destructive" : "default"} disabled={localized && state.saved && !children}>{label}</Button>
      </fieldset>
      {state.validation && <p role="alert">{state.validation.message}</p>}
      {state.pending && <p role="status">{localized ? t("access.saving") : "Salvando…"}</p>}
      {state.saved && <p role="status">{localized ? t("access.saved") : "Alteração salva."}</p>}
      {state.error && <p role="alert">{localized ? lifecycleError(t, state.error) : accessError(state.error)}</p>}
      {state.error?.status === 409 && <Button type="button" onClick={async () => {
        await client.invalidateQueries({ queryKey: model.key });
        retry.current = null;
        setState({});
      }}>{localized ? t("access.reload") : "Atualizar dados"}</Button>}
    </form>
  );
}

const tabs = [
  { id: "grupos", label: "Grupos", icon: "users" },
  { id: "usuarios", label: "Usuários", icon: "user" },
];

function Modal({ label, title, icon, screen, ariaLabel, children }) {
  const t = useLifecycleMessages();
  return <Dialog>
    <DialogTrigger asChild>
      <Button type="button" variant={icon ? "default" : "outline"} aria-label={ariaLabel}
        className={icon ? "min-h-11 active:bg-primary/80" : "h-auto min-h-9 max-w-full whitespace-normal break-words text-left"}>
        {icon && <Icon name={icon} />}{label}
      </Button>
    </DialogTrigger>
    <DialogContent aria-describedby={undefined} closeLabel={t("access.close")}
      className="max-h-[85dvh] overflow-y-auto"
      onOpenAutoFocus={event => {
        const field = event.target.querySelector("[data-cancel]") ||
          event.target.querySelector("input:not([disabled]):not([type=hidden])");
        if (field) {
          event.preventDefault();
          field.focus();
        }
      }}>
      <div class="flex items-center gap-3 pr-8">
        <DialogTitle className="break-words">{title}</DialogTitle>
        {screen && <HelpButton screen={screen} />}
      </div>
      {children}
    </DialogContent>
  </Dialog>;
}

function Admin({ model, tab }) {
  const page = tabs.find((item) => item.id === tab);
  const heading = useRef(null);
  useEffect(() => heading.current?.focus(), []);
  return <section class="mx-auto grid w-full min-w-0 max-w-[1000px] gap-4">
    {page && <a class="w-fit underline" href="#/cadastros">Cadastros</a>}
    <h1 ref={heading} tabIndex={-1} class="text-xl font-semibold">{page?.label ?? "Cadastros"}</h1>
    {page ? (page.id === "usuarios" ? <UserDirectory model={model} /> : <Groups model={model} />) :
      <nav aria-label="Seções de Cadastros" class="flex flex-wrap gap-2">
        {tabs.map(({ id, label, icon }) => <Button key={id} asChild variant="outline" className="min-h-11">
          <a href={"#/cadastros/" + id}><Icon name={icon} />{label}</a>
        </Button>)}
      </nav>}
  </section>;
}

function matches(search, ...values) {
  return values.some((value) => value?.toLocaleLowerCase().includes(search.trim().toLocaleLowerCase()));
}

function Groups({ model }) {
  const groups = useRead(model, groupsPath);
  const [search, setSearch] = useState("");
  return <Card><CardContent className="grid gap-4">
    <div class="flex flex-wrap items-end justify-between gap-3">
      <label class="grid gap-1">Buscar grupos
        <Input type="search" value={search} onInput={(event) => setSearch(event.currentTarget.value)} />
      </label>
      {model.can("group:write") && <Modal screen="erp.access.group.create" label="Criar grupo" title="Criar grupo" icon="plus">
        <WriteForm model={model} path={groupsPath} method="POST"
          payload={(data) => ({ code: data.get("code").trim(), name: data.get("name").trim() })}
          label="Salvar grupo">
          <label>Código<Input name="code" required /></label>
          <label>Nome<Input name="name" required /></label>
        </WriteForm>
      </Modal>}
    </div>
    <ReadState query={groups}>{({ items }) => {
      const results = items.filter((group) => matches(search, group.name, group.code));
      if (!results.length) return <p role="status">{items.length ? "Nenhum grupo corresponde à busca." : "Nenhum grupo cadastrado."}</p>;
      return <ul class="divide-y">{results.map((group) => <li key={group.id}
        class="flex flex-wrap items-center justify-between gap-3 py-3">
        <div class="min-w-0 break-words">
          <strong>{group.name}</strong>
          <p class="text-sm text-muted-foreground">{group.code}{group.systemGroup && " · Grupo de sistema"}</p>
          <p class="text-sm text-muted-foreground">Usuários vinculados: total indisponível</p>
        </div>
        <Modal screen="erp.access.group.edit" label={(model.can("group:write") && !group.systemGroup ? "Editar grupo " : "Detalhes de ") + group.name} title={group.name}>
          <GroupDetail model={model} groupId={group.id} />
        </Modal>
        {model.can("group:write") && !group.systemGroup && <GroupActions model={model} group={group} />}
      </li>)}</ul>;
    }}</ReadState>
  </CardContent></Card>;
}

function GroupDetail({ model, groupId }) {
  const t = useLifecycleMessages();
  const path = groupsPath + "/" + part(groupId);
  const detail = useRead(model, path);
  return <Card><CardContent className="grid gap-4">
    <ReadState query={detail}>{(group) => <>

      <p>Código: {group.code} · Versão: {group.version}{group.systemGroup && " · Grupo de sistema"}</p>
      {model.can("group:write") && !group.systemGroup && !group.archivedAt &&
        <WriteForm model={model} path={path} method="PATCH" label="Salvar nome"
          payload={(data) => ({ name: data.get("name").trim(), version: group.version })}>
          <label>Nome do grupo<Input key={group.version} name="name" defaultValue={group.name} required /></label>
        </WriteForm>}
      {model.can("group_permission:read") && <Permissions model={model} path={path + "/permissions"} systemGroup={group.systemGroup || Boolean(group.archivedAt)} />}
      {group.archivedAt && <p>{t("access.archived")}</p>}
    </>}</ReadState>
  </CardContent></Card>;
}

function Permissions({ model, path, systemGroup }) {
  const query = useRead(model, path);
  return <section class="grid gap-2">
    <h3 class="font-semibold">Permissões do grupo</h3>
    <ReadState query={query}>{({ items, version }) => {
      const unsupportedScope = items.some((item) => item.recordScope !== "all");
      const unsupportedCompany = items.some((item) => item.companyId && item.companyId !== model.scope.companyId);
      const canEdit = model.can("group_permission:write") && !systemGroup;
      return <>
        {items.length ? <ul>{items.map((item) => <li key={item.id}>
          {item.moduleCode}:{item.action} · {item.recordScope === "all" ? "Todos os registros" : "Alcance indisponível"} · {companyLabel(model, item.companyId)}
        </li>)}</ul> : <p>Nenhuma permissão cadastrada.</p>}
        {canEdit && (unsupportedScope
          ? <p role="alert">A edição está indisponível enquanto houver permissões com alcance incompatível.</p>
          : unsupportedCompany ? <p role="alert">A edição exige acesso ao cadastro das empresas vinculadas.</p>
          : <PermissionEditor key={version} model={model} path={path} version={version} items={items} />)}
      </>;
    }}</ReadState>
  </section>;
}

function PermissionEditor({ model, path, version, items }) {
  const [rows, setRows] = useState(() => items.map((item, index) => ({ ...item, row: index })));
  const next = useRef(items.length);
  return <WriteForm model={model} path={path} method="PUT" label="Salvar permissões"
    payload={(data) => ({
      version,
      permissions: rows.map(({ row }) => ({
        moduleCode: data.get("module" + row).trim(),
        action: data.get("action" + row).trim(),
        companyId: data.get("company" + row).trim() || null,
        recordScope: "all",
      })),
    })}>
    {rows.map((item, index) => <fieldset key={item.row} class="grid gap-2 rounded-md border p-3">
      <legend>Permissão {index + 1}</legend>
      <label>Módulo<Input name={"module" + item.row} defaultValue={item.moduleCode} required /></label>
      <label>Ação<Input name={"action" + item.row} defaultValue={item.action} required /></label>
      <label>Empresa<select name={"company" + item.row} defaultValue={item.companyId ?? ""}>
        <option value="">Todo o tenant</option>
        <option value={model.scope.companyId}>Empresa ativa</option>
      </select></label>
      <p>Alcance: Todos os registros</p>
      <Button type="button" variant="outline" aria-label={"Remover permissão " + (index + 1)}
        onClick={() => setRows(rows.filter((row) => row.row !== item.row))}>Remover</Button>
    </fieldset>)}
    <Button type="button" variant="outline" onClick={() => {
      setRows([...rows, { row: next.current++ }]);
    }}>Adicionar permissão</Button>
  </WriteForm>;
}

function companyLabel(model, companyId) {
  if (!companyId) return "Todo o tenant";
  return companyId === model.scope.companyId ? "Empresa ativa" : "Outra empresa";
}

// Nome da empresa vem da lista já carregada pelo seletor de empresa (cache em
// memória de company-switch.js), sem nova chamada: a fatia do detalhe só
// recebe companyId no vínculo.
function companyName(model, companyId) {
  if (!companyId) return null;
  const companies = model.ctx.switcher?.listCompanies?.() ?? [];
  const company = companies.find((item) => item.id === companyId);
  return company ? company.legalName || company.name || null : null;
}

function linkCompanyLabel(model, companyId, t) {
  if (!companyId) return t("access.detail.all_companies");
  return companyName(model, companyId) ??
    (companyId === model.scope.companyId ? t("access.detail.company_active") : t("access.detail.company_other"));
}

function UserDetailModal({ model, user }) {
  const t = useLifecycleMessages();
  const name = user.name || user.email;
  return <Modal label={t("access.detail.action")} ariaLabel={t("access.detail.action_for", { name })}
    title={t("access.detail.title", { name })}>
    <UserDetail model={model} user={user} />
  </Modal>;
}

function UserDetail({ model, user }) {
  const t = useLifecycleMessages();
  const client = useQueryClient();
  // Reabrir o detalhe sempre revalida (cartão pAUy6SPQ): o cache por tenant usa
  // staleTime de 30 s, e outro administrador pode ter mudado nome, status ou
  // grupos. Com dado em cache, a tela aparece na hora e a resposta nova entra
  // em seguida, sem passar por "Carregando…".
  const query = useQuery({
    ...readOptions(model, "/users/" + part(user.id)),
    staleTime: 0,
    refetchOnMount: "always",
  });
  if (query.isPending) return <p role="status">{t("access.detail.loading")}</p>;
  if (query.isError) {
    const notFound = query.error?.status === 404 || query.error?.code === "USER_NOT_FOUND";
    return <div class="grid gap-2">
      <p role="alert">{notFound ? t("access.error.USER_NOT_FOUND") : accessError(query.error)}</p>
      <div class="flex flex-wrap gap-2">
        {notFound && <Button type="button" variant="outline"
          onClick={() => client.invalidateQueries({ queryKey: model.key })}>{t("access.detail.reload_list")}</Button>}
        <Button type="button" variant="outline" onClick={() => query.refetch()}>{t("access.detail.retry")}</Button>
      </div>
    </div>;
  }
  const detail = query.data;
  const name = detail.name || detail.email || user.name || user.email;
  const links = Array.isArray(detail.groups) ? detail.groups : [];
  return <div class="grid gap-3 text-sm">
    <dl class="grid gap-2">
      <div class="grid gap-0.5"><dt class="text-muted-foreground">{t("access.detail.name")}</dt>
        <dd class="break-words">{name}</dd></div>
      <div class="grid gap-0.5"><dt class="text-muted-foreground">{t("access.detail.email")}</dt>
        <dd class="break-words">{detail.email || "—"}</dd></div>
      <div class="grid gap-0.5"><dt class="text-muted-foreground">{t("access.detail.status")}</dt>
        <dd>{statusLabel(detail.status, t)}</dd></div>
      <div class="grid gap-0.5"><dt class="text-muted-foreground">{t("access.detail.version")}</dt>
        <dd>{detail.version ?? "—"}</dd></div>
    </dl>
    {detail.status === "pending_auth" && !links.length &&
      <p role="alert" class="rounded-md border px-3 py-2">{t("access.detail.pending_no_groups")}</p>}
    <section class="grid gap-2" aria-label={t("access.detail.groups")}>
      <h2 class="text-base font-semibold">{t("access.detail.groups")}</h2>
      {links.length ? <ul class="grid gap-1">{links.map((item) => <li key={item.groupId}
        class="rounded-md border px-3 py-2">
        <strong class="break-words">{item.groupName || item.groupCode}</strong>
        <span class="text-muted-foreground"> · {linkCompanyLabel(model, item.companyId, t)}</span>
      </li>)}</ul> : <p role="status">{t("access.detail.no_groups")}</p>}
    </section>
  </div>;
}

function UserDirectory({ model }) {
  const t = useLifecycleMessages();
  const canList = model.can("user:read");
  const canReadLinks = model.can("user_group:read");
  const users = useRead(model, "/users?limit=200", canList);
  const groups = useRead(model, groupsPath, (canList && canReadLinks) || model.can("user:write"));
  return <Card><CardContent className="grid gap-4">
    <div class="flex flex-wrap justify-end gap-2">
      {model.can("user:write") && <Modal screen="erp.access.user.invite" label={t("access.create")} title={t("access.create")}>
        <CreateUser model={model} groups={groups} />
      </Modal>}
    </div>
    {canList
      ? <ReadState query={users}>{({ items }) => <UserList model={model} users={items} groups={groups} />}</ReadState>
      : <p role="status">A listagem de usuários exige permissão de leitura de usuários.</p>}
  </CardContent></Card>;
}

const pageSize = 12;
const userGroupsPath = (userId) => "/users/" + part(userId) + "/groups";

function UserList({ model, users, groups }) {
  const t = useLifecycleMessages();
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState("");
  const [groupId, setGroupId] = useState("");
  const [page, setPage] = useState(0);
  const canReadLinks = model.can("user_group:read");
  const statuses = [...new Set(users.map((user) => user.status).filter(Boolean))];
  const results = users.filter((user) => (!status || user.status === status) && matches(search, user.name, user.email));
  const lastPage = Math.max(0, Math.ceil(results.length / pageSize) - 1);
  const currentPage = Math.min(page, lastPage);
  const pageUsers = results.slice(currentPage * pageSize, (currentPage + 1) * pageSize);
  const links = useQueries({
    queries: canReadLinks ? pageUsers.map((user) => readOptions(model, userGroupsPath(user.id))) : [],
  });
  const filterByGroup = canReadLinks && Boolean(groupId);
  const matchesGroup = (query) => query?.isSuccess && query.data.items.some((item) => item.groupId === groupId);
  return <>
    <div class="flex flex-wrap gap-3">
      <label class="grid gap-1">Buscar usuários
        <Input type="search" value={search} onInput={(event) => {
          setSearch(event.currentTarget.value);
          setPage(0);
        }} />
      </label>
      <label class="grid gap-1">Status
        <select class="h-9 rounded-md border bg-background px-2" value={status} onChange={(event) => {
          setStatus(event.currentTarget.value);
          setPage(0);
        }}>
          <option value="">Todos</option>
          {statuses.map((value) => <option key={value} value={value}>{statusLabel(value, t)}</option>)}
        </select>
      </label>
      {canReadLinks && <ReadState query={groups}>{({ items }) => <label class="grid gap-1">Departamento nesta página
        <select aria-describedby="group-filter-scope" class="h-9 rounded-md border bg-background px-2" value={groupId}
          onChange={(event) => setGroupId(event.currentTarget.value)}>
          <option value="">Todos</option>
          {items.map((group) => <option key={group.id} value={group.id}>{group.name}</option>)}
        </select>
      </label>}</ReadState>}
    </div>
    {canReadLinks && <p id="group-filter-scope" class="text-sm text-muted-foreground">
      O filtro por departamento verifica apenas os usuários desta página, até 12 por vez.
    </p>}
    {filterByGroup && links.some((query) => query.isPending) &&
      <p role="status">Verificando vínculos nesta página…</p>}
    {filterByGroup && links.some((query) => query.isError) &&
      <p role="alert">Alguns vínculos desta página não puderam ser verificados. A lista mostra apenas vínculos confirmados.</p>}
    {users.length === 200 && <p role="status">A busca abrange os 200 usuários retornados pela API.</p>}
    {!results.length && <p role="status">{users.length ? "Nenhum usuário corresponde aos filtros." : "Nenhum usuário cadastrado."}</p>}
    {filterByGroup && links.every((query) => query.isSuccess && !matchesGroup(query)) &&
      pageUsers.length > 0 && <p role="status">Nenhum usuário deste departamento nesta página.</p>}
    <ul class="divide-y">{pageUsers.map((user, index) => {
      const query = links[index];
      if (filterByGroup && !matchesGroup(query)) return null;
      const name = user.name || user.email;
      return <li key={user.id} class="flex flex-wrap items-center gap-3 py-3">
        <span aria-hidden="true" class="grid size-9 shrink-0 place-items-center rounded-full bg-muted font-semibold">
          {name.trim().split(/\s+/).slice(0, 2).map((part) => part[0]).join("").toUpperCase()}
        </span>
        <div class="min-w-0 flex-1 break-words">
          <strong>{name}</strong><p class="text-sm text-muted-foreground">{user.email}</p>
          {query && <ReadState query={query}>{({ items }) => items.length ? <ul class="mt-1 flex flex-wrap gap-1">
            {items.map((item) => <li key={item.groupId} class="rounded-full border px-2 text-xs">{item.groupName}</li>)}
          </ul> : <p class="text-xs text-muted-foreground">Sem departamentos</p>}</ReadState>}
        </div>
        <span class="rounded-full border px-2 py-1 text-xs">{statusLabel(user.status, t)}</span>
        {model.can("user:read") && <UserDetailModal model={model} user={user} />}
        {model.can("user:write") && <UserActions model={model} user={user} />}
        {canReadLinks && <Modal screen="erp.access.user.links" label={"Gerenciar vínculos de " + name} title={name}>
          <ReadState query={groups}>{({ items }) => <UserLinks model={model} groups={items} userId={user.id} />}</ReadState>
        </Modal>}
      </li>;
    })}</ul>
    {lastPage > 0 && <nav aria-label="Páginas de usuários" class="flex flex-wrap items-center gap-2">
      <Button variant="outline" disabled={!currentPage} onClick={() => setPage(currentPage - 1)}>Anterior</Button>
      <span>Página {currentPage + 1} de {lastPage + 1}</span>
      <Button variant="outline" disabled={currentPage === lastPage} onClick={() => setPage(currentPage + 1)}>Próxima</Button>
    </nav>}
  </>;
}

function statusLabel(status, t) {
  return ({
    active: t("access.status.active"),
    disabled: t("access.disabled"),
    inactive: t("access.status.inactive"),
    suspended: t("access.status.suspended"),
    pending_auth: t("access.status.pending_auth"),
  })[status] ?? status ?? t("access.status.unknown");
}

function UserLinks({ model, groups, userId }) {
  const t = useLifecycleMessages();
  const [groupId, selectGroup] = useState("");
  const path = userGroupsPath(userId);
  const links = useRead(model, path);
  return <ReadState query={links}>{({ items }) => <>
      {items.length ? <ul>{items.map((item) => <li key={item.groupId} class="mb-2 rounded-md border px-3 py-2 text-sm">
        {item.groupName} · {companyLabel(model, item.companyId)}
        {model.can("user_group:write") && <ConfirmAction model={model} action="unlink"
          path={path + "/" + part(item.groupId)} method="DELETE" />}
      </li>)}</ul> : <p>Nenhum vínculo cadastrado.</p>}
      {model.can("user_group:write") && <>
        <label>Departamento do vínculo
          <select value={groupId} onChange={(event) => selectGroup(event.currentTarget.value)}>
            <option value="">Selecione um departamento</option>
            {groups.filter(group => !group.archivedAt).map((group) => <option key={group.id} value={group.id}>{group.name}</option>)}
          </select>
        </label>
        {groups.some(group => group.id === groupId && !group.archivedAt) &&
          <WriteForm key={path + groupId} model={model} path={path + "/" + part(groupId)} method="PUT"
          payload={(data) => ({ companyId: data.get("company") || null })}
          label={t("access.link")} localized>
          <label>Empresa do vínculo
            <select name="company" defaultValue={(items.find((item) => item.groupId === groupId) ?? model.scope).companyId ?? ""}>
              <option value={model.scope.companyId}>Empresa ativa</option>
              {items.some((item) => item.groupId === groupId && item.companyId && item.companyId !== model.scope.companyId) &&
                <option value={items.find((item) => item.groupId === groupId).companyId}>Empresa do vínculo existente</option>}
              <option value="">Todo o tenant</option>
            </select>
          </label>
        </WriteForm>}
      </>}
    </>}</ReadState>;
}

function lifecycleError(t, error) {
  const known = ["EMAIL_TAKEN", "GROUP_ARCHIVED", "VERSION_CONFLICT", "INVITE_NOT_PENDING",
    "GROUP_IN_USE", "PERMISSION_ESCALATION", "GROUP_PROTECTED", "PASSWORD_POLICY", "USER_PENDING_ACTIVATION"];
  const key = known.includes(error.code) ? error.code : [401, 403, 409].includes(error.status) ? error.status : "generic";
  return t("access.error." + key);
}

function ActivationToken({ token }) {
  const t = useLifecycleMessages();
  const input = useRef(null);
  useEffect(() => input.current?.focus(), []);
  return <div class="grid gap-2">
    <p role="status">{t("access.token_notice")}</p>
    <label>{t("access.token")}<Input ref={input} readOnly value={token} /></label>
  </div>;
}

function CreateUser({ model, groups }) {
  const t = useLifecycleMessages();
  const [token, setToken] = useState("");
  const groupFieldset = useRef(null);
  if (token) return <ActivationToken token={token} />;
  return <WriteForm model={model} path="/users" method="POST" label={t("access.create")}
    localized onSaved={result => setToken(result.bootstrapToken)}
    // ADR 0056 §5: usuário sem grupo/permissão não loga. O convite sempre é
    // emitido, então criar sem vínculo geraria um código que não ativa — o
    // envio é bloqueado até escolher ao menos um grupo.
    validate={data => data.getAll("group").length ? undefined : {
      message: t("access.groups_required"),
      focus: () => (groupFieldset.current?.querySelector("input[name=group]") || groupFieldset.current)?.focus(),
    }}
    payload={data => ({
      name: data.get("name").trim(),
      email: data.get("email").trim(),
      groups: data.getAll("group").map(groupId => ({
        groupId, ...(data.get("company:" + groupId) && { companyId: data.get("company:" + groupId) }),
      })),
    })}>
    <label>{t("access.name")}<Input name="name" required /></label>
    <label>{t("access.email")}<Input name="email" type="email" required /></label>
    <ReadState query={groups}>{({ items }) => <fieldset ref={groupFieldset} tabIndex={-1} class="grid gap-2">
      <legend>{t("access.groups")}</legend>
      {items.filter(group => !group.archivedAt).map(group => <fieldset key={group.id} class="grid gap-1 rounded-md border p-2">
        <label><input type="checkbox" name="group" value={group.id} /> {group.name}</label>
        <label>{t("access.company")}<select name={"company:" + group.id}>
          <option value={model.scope.companyId}>{t("access.active_company")}</option>
          <option value="">{t("access.tenant")}</option>
        </select></label>
      </fieldset>)}
    </fieldset>}</ReadState>
  </WriteForm>;
}

function ConfirmAction({ model, action, path, method = "POST", version, destructive = false }) {
  const t = useLifecycleMessages();
  const label = t("access." + action);
  return <Modal label={label} title={label}>
    <ActionForm {...{ model, action, path, method, version, destructive }} />
  </Modal>;
}

function ActionForm({ model, action, path, method, version, destructive }) {
  const t = useLifecycleMessages();
  const [token, setToken] = useState("");
  if (token) return <ActivationToken token={token} />;
  return <>
    <p>{t("access.confirm." + action)}</p>
    <WriteForm model={model} path={path} method={method} label={t("access.confirm")} localized
      destructive={destructive} payload={() => version === undefined ? undefined : { version }}
      onSaved={action === "resend" ? result => setToken(result.bootstrapToken) : undefined} />
    <DialogClose asChild><Button type="button" variant="outline" data-cancel>{t("access.cancel")}</Button></DialogClose>
  </>;
}

function passwordPolicyViolated(password) {
  return typeof password !== "string" || password.length < 6 || !/\p{L}/u.test(password) || !/\d/.test(password);
}

function ResetPassword({ model, user, path }) {
  const t = useLifecycleMessages();
  return <WriteForm model={model} path={path + "/reset-password"} method="POST" label="Salvar nova senha" localized
    validate={data => passwordPolicyViolated(data.get("password"))
      ? { field: "password", message: t("access.error.PASSWORD_POLICY") }
      : data.get("password") !== data.get("password_confirmation")
        ? { field: "password_confirmation", message: t("access.error.PASSWORD_MISMATCH") }
        : undefined}
    payload={data => ({ password: data.get("password"), version: user.version })}>
    <label>Nova senha<Input name="password" type="password" autocomplete="new-password" required /></label>
    <label>Confirmar nova senha<Input name="password_confirmation" type="password" autocomplete="new-password" required /></label>
  </WriteForm>;
}

function UserActions({ model, user }) {
  const path = "/users/" + part(user.id);
  return <div class="flex flex-wrap gap-2">
    {Number.isInteger(user.version) && <Modal label="Editar usuário" title={"Editar " + (user.name || user.email)}>
      <WriteForm model={model} path={path} method="PATCH" label="Salvar nome" localized
        payload={data => ({ name: data.get("name").trim(), version: user.version })}>
        <label>Nome<Input key={user.version} name="name" defaultValue={user.name} required pattern={".*\\S.*"} /></label>
      </WriteForm>
    </Modal>}
    {Number.isInteger(user.version) && user.status !== "pending_auth" &&
      <Modal label="Redefinir senha" title={"Redefinir senha de " + (user.name || user.email)}>
        <p>As sessões do usuário serão encerradas após a redefinição.</p>
        <ResetPassword model={model} user={user} path={path} />
        <DialogClose asChild><Button type="button" variant="outline">Fechar</Button></DialogClose>
      </Modal>}
    {Number.isInteger(user.version) && (user.status === "active" || user.status === "disabled") &&
      <ConfirmAction model={model} action={user.status === "disabled" ? "reactivate" : "deactivate"}
        path={path + (user.status === "disabled" ? "/reactivate" : "/deactivate")} version={user.version}
        destructive={user.status === "active"} />}
    {user.status === "pending_auth" &&
      <ConfirmAction model={model} action="resend" path={path + "/resend-invite"} />}
    <ConfirmAction model={model} action="revoke" path={path + "/revoke-sessions"} destructive />
  </div>;
}

function GroupActions({ model, group }) {
  if (!Number.isInteger(group.version)) return null;
  const path = groupsPath + "/" + part(group.id);
  return <div class="flex flex-wrap gap-2">
    {!group.archivedAt && <ConfirmAction model={model} action="archive"
      path={path + "/archive"} version={group.version} destructive />}
    <ConfirmAction model={model} action="delete" path={path} method="DELETE" version={group.version} destructive />
  </div>;
}
