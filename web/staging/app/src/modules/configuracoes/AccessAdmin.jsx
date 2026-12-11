import { Language, translator } from "../../i18n.js";
import lifecycle from "./access-lifecycle.pt-BR.json";
import financeMessages from "./access-finance.pt-BR.json";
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
import { accessRequest, accessScope } from "./access-api.js";
import { canAccess } from "./access-route.js";

const groupsPath = "/groups";
const part = encodeURIComponent;
const messages = { ...lifecycle, ...financeMessages };
const lifecycleLocales = { "es-419": lifecycleEs };

function useLifecycleMessages() {
  const { locale } = useContext(Language);
  return translator(messages, lifecycleLocales[locale]);
}

export default function AccessAdmin({ ctx, activeTab }) {
  const t = useLifecycleMessages();
  const user = ctx.session.currentUser?.();
  const scope = canAccess(user) && accessScope(ctx);
  if (!scope) return <p role="alert">{t("access.forbidden")}</p>;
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
  if (path === selectableFinancePath) return "user:write";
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

function accessErrorFor(t, error) {
  const key = [401, 403, 409].includes(error?.status) ? error.status : "generic";
  return t("access.error." + key);
}

function ReadState({ query, children }) {
  const t = useLifecycleMessages();
  if (query.isError) return <div><p role="alert">{accessErrorFor(t, query.error)}</p>
    <Button type="button" onClick={() => query.refetch()}>{t("access.refresh")}</Button></div>;
  if (query.isPending) return <p role="status">{t("access.loading")}</p>;
  return children(query.data);
}

function WriteForm({ model, path, method, payload, children, label, onSaved, validate, localized = false, destructive = false, blocked = false }) {
  const t = useLifecycleMessages();
  const client = useQueryClient();
  const active = useRef(null);
  const retry = useRef(null);
  const [state, setState] = useState({});
  useEffect(() => () => active.current?.abort(), []);

  async function submit(event) {
    event.preventDefault();
    if (blocked || active.current || (state.error?.status === 409 || (state.saved && localized && !children))) return;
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
        <Button type="submit" variant={destructive ? "destructive" : "default"} disabled={blocked || (localized && state.saved && !children)}>{label}</Button>
      </fieldset>
      {state.validation && <p role="alert">{state.validation.message}</p>}
      {state.pending && <p role="status">{t("access.saving")}</p>}
      {state.saved && <p role="status">{t("access.saved")}</p>}
      {state.error && <p role="alert">{lifecycleError(t, state.error)}</p>}
      {state.error?.status === 409 && <Button type="button" onClick={async () => {
        await client.invalidateQueries({ queryKey: model.key });
        retry.current = null;
        setState({});
      }}>{t("access.reload")}</Button>}
    </form>
  );
}

const tabs = [
  { id: "grupos", key: "access.tab.groups", icon: "users" },
  { id: "usuarios", key: "access.tab.users", icon: "user" },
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
  const t = useLifecycleMessages();
  const page = tabs.find((item) => item.id === tab);
  const heading = useRef(null);
  useEffect(() => heading.current?.focus(), []);
  return <section class="mx-auto grid w-full min-w-0 max-w-[1000px] gap-4">
    {page && <a class="w-fit underline" href="#/cadastros">{t("access.title")}</a>}
    <h1 ref={heading} tabIndex={-1} class="text-xl font-semibold">{page ? t(page.key) : t("access.title")}</h1>
    {page ? (page.id === "usuarios" ? <UserDirectory model={model} /> : <Groups model={model} />) :
      <nav aria-label={t("access.sections")} class="flex flex-wrap gap-2">
        {tabs.map(({ id, key, icon }) => <Button key={id} asChild variant="outline" className="min-h-11">
          <a href={"#/cadastros/" + id}><Icon name={icon} />{t(key)}</a>
        </Button>)}
      </nav>}
  </section>;
}

function matches(search, ...values) {
  return values.some((value) => value?.toLocaleLowerCase().includes(search.trim().toLocaleLowerCase()));
}

function Groups({ model }) {
  const t = useLifecycleMessages();
  const groups = useRead(model, groupsPath);
  const [search, setSearch] = useState("");
  return <Card><CardContent className="grid gap-4">
    <div class="flex flex-wrap items-end justify-between gap-3">
      <label class="grid gap-1">{t("access.groups_search")}
        <Input type="search" value={search} onInput={(event) => setSearch(event.currentTarget.value)} />
      </label>
      {model.can("group:write") && <Modal screen="erp.access.group.create" label={t("access.group.create")} title={t("access.group.create")} icon="plus">
        <WriteForm model={model} path={groupsPath} method="POST" localized
          payload={(data) => ({ code: data.get("code").trim(), name: data.get("name").trim() })}
          label={t("access.group.save")}>
          <label>{t("access.code")}<Input name="code" required /></label>
          <label>{t("access.name")}<Input name="name" required /></label>
        </WriteForm>
      </Modal>}
    </div>
    <ReadState query={groups}>{({ items }) => {
      const results = items.filter((group) => matches(search, group.name, group.code));
      if (!results.length) return <p role="status">{items.length ? t("access.groups_filtered_empty") : t("access.groups_empty")}</p>;
      return <ul class="divide-y">{results.map((group) => <li key={group.id}
        class="flex flex-wrap items-center justify-between gap-3 py-3">
        <div class="min-w-0 break-words">
          <strong>{group.name}</strong>
          <p class="text-sm text-muted-foreground">{group.code}{group.systemGroup && " · " + t("access.system_group")}</p>
          <p class="text-sm text-muted-foreground">{t("access.group_members")}</p>
        </div>
        <Modal screen="erp.access.group.edit"
          label={(model.can("group:write") && !group.systemGroup ? t("access.group.edit", { name: group.name }) : t("access.group.details", { name: group.name }))}
          title={group.name}>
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

      <p>{t("access.group.code_version", { code: group.code, version: group.version })}{group.systemGroup && " · " + t("access.system_group")}</p>
      {model.can("group:write") && !group.systemGroup && !group.archivedAt &&
        <WriteForm model={model} path={path} method="PATCH" label={t("access.save_name")} localized
          payload={(data) => ({ name: data.get("name").trim(), version: group.version })}>
          <label>{t("access.group_name")}<Input key={group.version} name="name" defaultValue={group.name} required /></label>
        </WriteForm>}
      {model.can("group_permission:read") && <Permissions model={model} path={path + "/permissions"} systemGroup={group.systemGroup || Boolean(group.archivedAt)} />}
      {group.archivedAt && <p>{t("access.archived")}</p>}
    </>}</ReadState>
  </CardContent></Card>;
}

function Permissions({ model, path, systemGroup }) {
  const t = useLifecycleMessages();
  const query = useRead(model, path);
  return <section class="grid gap-2">
    <h3 class="font-semibold">{t("access.permissions")}</h3>
    <ReadState query={query}>{({ items, version }) => {
      const unsupportedScope = items.some((item) => item.recordScope !== "all");
      const unsupportedCompany = items.some((item) => item.companyId && item.companyId !== model.scope.companyId);
      const canEdit = model.can("group_permission:write") && !systemGroup;
      return <>
        {items.length ? <ul>{items.map((item) => <li key={item.id}>
          {item.moduleCode}:{item.action} · {item.recordScope === "all" ? t("access.records_all") : t("access.scope_unavailable")} · {companyLabel(model, item.companyId, t)}
        </li>)}</ul> : <p>{t("access.permissions_empty")}</p>}
        {canEdit && (unsupportedScope
          ? <p role="alert">{t("access.permissions_scope_blocked")}</p>
          : unsupportedCompany ? <p role="alert">{t("access.permissions_company_blocked")}</p>
          : <PermissionEditor key={version} model={model} path={path} version={version} items={items} />)}
      </>;
    }}</ReadState>
  </section>;
}

function PermissionEditor({ model, path, version, items }) {
  const t = useLifecycleMessages();
  const [rows, setRows] = useState(() => items.map((item, index) => ({ ...item, row: index })));
  const next = useRef(items.length);
  return <WriteForm model={model} path={path} method="PUT" label={t("access.permissions_save")} localized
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
      <legend>{t("access.permission_n", { n: index + 1 })}</legend>
      <label>{t("access.module")}<Input name={"module" + item.row} defaultValue={item.moduleCode} required /></label>
      <label>{t("access.action")}<Input name={"action" + item.row} defaultValue={item.action} required /></label>
      <label>{t("access.permission_company")}<select name={"company" + item.row} defaultValue={item.companyId ?? ""}>
        <option value="">{t("access.tenant")}</option>
        <option value={model.scope.companyId}>{t("access.active_company")}</option>
      </select></label>
      <p>{t("access.scope_all")}</p>
      <Button type="button" variant="outline" aria-label={t("access.remove_permission", { n: index + 1 })}
        onClick={() => setRows(rows.filter((row) => row.row !== item.row))}>{t("access.remove")}</Button>
    </fieldset>)}
    <Button type="button" variant="outline" onClick={() => {
      setRows([...rows, { row: next.current++ }]);
    }}>{t("access.add_permission")}</Button>
  </WriteForm>;
}

function companyLabel(model, companyId, t) {
  if (!companyId) return t("access.tenant");
  return companyId === model.scope.companyId ? t("access.active_company") : t("access.company_other");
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
      <p role="alert">{notFound ? t("access.error.USER_NOT_FOUND") : accessErrorFor(t, query.error)}</p>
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
    {detail.status === "pending_auth" && links.length && links.every((item) => !item.companyId) &&
      <p role="alert" class="rounded-md border px-3 py-2">{t("access.detail.pending_no_company")}</p>}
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
      : <p role="status">{t("access.user_list_forbidden")}</p>}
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
      <label class="grid gap-1">{t("access.users_search")}
        <Input type="search" value={search} onInput={(event) => {
          setSearch(event.currentTarget.value);
          setPage(0);
        }} />
      </label>
      <label class="grid gap-1">{t("access.status")}
        <select class="h-9 rounded-md border bg-background px-2" value={status} onChange={(event) => {
          setStatus(event.currentTarget.value);
          setPage(0);
        }}>
          <option value="">{t("access.all")}</option>
          {statuses.map((value) => <option key={value} value={value}>{statusLabel(value, t)}</option>)}
        </select>
      </label>
      {canReadLinks && <ReadState query={groups}>{({ items }) => <label class="grid gap-1">{t("access.group_filter")}
        <select aria-describedby="group-filter-scope" class="h-9 rounded-md border bg-background px-2" value={groupId}
          onChange={(event) => setGroupId(event.currentTarget.value)}>
          <option value="">{t("access.all")}</option>
          {items.map((group) => <option key={group.id} value={group.id}>{group.name}</option>)}
        </select>
      </label>}</ReadState>}
    </div>
    {canReadLinks && <p id="group-filter-scope" class="text-sm text-muted-foreground">
      {t("access.group_filter_scope")}
    </p>}
    {filterByGroup && links.some((query) => query.isPending) &&
      <p role="status">{t("access.links_checking")}</p>}
    {filterByGroup && links.some((query) => query.isError) &&
      <p role="alert">{t("access.links_partial_error")}</p>}
    {users.length === 200 && <p role="status">{t("access.search_limit")}</p>}
    {!results.length && <p role="status">{users.length ? t("access.users_filtered_empty") : t("access.users_empty")}</p>}
    {filterByGroup && links.every((query) => query.isSuccess && !matchesGroup(query)) &&
      pageUsers.length > 0 && <p role="status">{t("access.group_page_empty")}</p>}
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
          </ul> : <p class="text-xs text-muted-foreground">{t("access.no_departments")}</p>}</ReadState>}
        </div>
        <span class="rounded-full border px-2 py-1 text-xs">{statusLabel(user.status, t)}</span>
        {model.can("user:read") && <UserDetailModal model={model} user={user} />}
        {model.can("user:write") && <UserActions model={model} user={user} />}
        {canReadLinks && <Modal screen="erp.access.user.links" label={t("access.manage_links", { name })} title={name}>
          <ReadState query={groups}>{({ items }) => <UserLinks model={model} groups={items} userId={user.id} />}</ReadState>
        </Modal>}
      </li>;
    })}</ul>
    {lastPage > 0 && <nav aria-label={t("access.users_pages")} class="flex flex-wrap items-center gap-2">
      <Button variant="outline" disabled={!currentPage} onClick={() => setPage(currentPage - 1)}>{t("access.previous")}</Button>
      <span>{t("access.page_of", { page: currentPage + 1, total: lastPage + 1 })}</span>
      <Button variant="outline" disabled={currentPage === lastPage} onClick={() => setPage(currentPage + 1)}>{t("access.next")}</Button>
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
        {item.groupName} · {companyLabel(model, item.companyId, t)}
        {model.can("user_group:write") && <ConfirmAction model={model} action="unlink"
          path={path + "/" + part(item.groupId)} method="DELETE" />}
      </li>)}</ul> : <p>{t("access.no_links")}</p>}
      {model.can("user_group:write") && <>
        <label>{t("access.link_department")}
          <select value={groupId} onChange={(event) => selectGroup(event.currentTarget.value)}>
            <option value="">{t("access.select_department")}</option>
            {groups.filter(group => !group.archivedAt).map((group) => <option key={group.id} value={group.id}>{group.name}</option>)}
          </select>
        </label>
        {groups.some(group => group.id === groupId && !group.archivedAt) &&
          <WriteForm key={path + groupId} model={model} path={path + "/" + part(groupId)} method="PUT"
          payload={(data) => ({ companyId: data.get("company") || null })}
          label={t("access.link")} localized>
          <label>{t("access.link_company")}
            <select name="company" defaultValue={(items.find((item) => item.groupId === groupId) ?? model.scope).companyId ?? ""}>
              <option value={model.scope.companyId}>{t("access.active_company")}</option>
              {items.some((item) => item.groupId === groupId && item.companyId && item.companyId !== model.scope.companyId) &&
                <option value={items.find((item) => item.groupId === groupId).companyId}>{t("access.link_company_existing")}</option>}
              <option value="">{t("access.tenant")}</option>
            </select>
          </label>
        </WriteForm>}
      </>}
    </>}</ReadState>;
}

function lifecycleError(t, error) {
  const known = ["EMAIL_TAKEN", "GROUP_ARCHIVED", "VERSION_CONFLICT", "INVITE_NOT_PENDING",
    "GROUP_IN_USE", "PERMISSION_ESCALATION", "GROUP_PROTECTED", "PASSWORD_POLICY", "USER_PENDING_ACTIVATION",
    "COMPANY_NOT_ALLOWED", "NO_PERMISSION", "FINANCE_SCOPE_ESCALATION"];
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

const selectableFinancePath = "/finance-scope/selectable-companies";
const financeScopePath = (id) => "/users/" + part(id) + "/finance-scope";

function useFinanceOptions(model) {
  const canRead = model.can("user:read");
  const actor = useRead(model, financeScopePath(model.scope.userId), canRead);
  const selectable = useRead(model, selectableFinancePath);
  // A lista da sessao pode coincidir nos dois escopos. O GET do ator distingue os modos.
  const global = canRead && actor.isSuccess && actor.data.scope === "global";
  const ids = model.ctx.session.currentUser?.()?.financeCompanyIds;
  const companies = selectable.data?.items?.filter(({ id }) => global || !Array.isArray(ids) || ids.includes(id)) ?? [];
  return { global, companies, selectable, actor: canRead ? actor : null,
    ready: selectable.isSuccess && (!canRead || actor.isSuccess) };
}

function financeScopePayload(data) {
  const scope = data.get("financeScope");
  return { scope, companyIds: scope === "restricted" ? data.getAll("financeCompany") : [] };
}

function FinanceFields({ options, initialScope = "restricted", initialIds = [] }) {
  const t = useLifecycleMessages();
  const [choice, setScope] = useState(initialScope);
  const scope = options.global ? choice : "restricted";
  const query = options.actor && !options.actor.isSuccess ? options.actor : options.selectable;
  return <fieldset class="grid gap-2 rounded-md border p-2">
    <legend>{t("access.finance.title")}</legend>
    <ReadState query={query}>{() => options.ready && <>
      {options.global && <label><input type="radio" name="financeScope" value="global"
        checked={scope === "global"} onChange={() => setScope("global")} /> {t("access.finance.global")}</label>}
      <label><input type="radio" name="financeScope" value="restricted"
        checked={scope === "restricted"} onChange={() => setScope("restricted")} /> {t("access.finance.restricted")}</label>
      <fieldset hidden={scope !== "restricted"} disabled={scope !== "restricted"} class="grid gap-1">
        {options.companies.length === 0 && <p>{t("access.finance.empty")}</p>}
        <p>{t("access.finance.empty_scope")}</p>
        {options.companies.map(({ id, name, document }) => <label key={id}>
          <input type="checkbox" name="financeCompany" value={id} defaultChecked={initialIds.includes(id)} /> {name} · {document}
        </label>)}
      </fieldset>
    </>}</ReadState>
  </fieldset>;
}

function EditFinanceScope({ model, userId }) {
  const t = useLifecycleMessages();
  const path = financeScopePath(userId);
  const query = useRead(model, path);
  const options = useFinanceOptions(model);
  return <ReadState query={query}>{({ scope, companyIds }) => {
    const outside = options.ready && (!options.global && scope === "global" ||
      companyIds.some(id => !options.companies.some(company => company.id === id)));
    if (outside) return <p role="alert">{t("access.error.FINANCE_SCOPE_ESCALATION")}</p>;
    return <WriteForm model={model} path={path} method="PUT" payload={financeScopePayload}
      blocked={!options.ready} label={t("access.finance.save")}>
      <FinanceFields key={JSON.stringify([scope, companyIds])} options={options}
        initialScope={scope} initialIds={companyIds} />
    </WriteForm>;
  }}</ReadState>;
}

function CreateUser({ model, groups }) {
  const t = useLifecycleMessages();
  const [token, setToken] = useState("");
  const groupFieldset = useRef(null);
  const options = useFinanceOptions(model);
  if (token) return <ActivationToken token={token} />;
  return <WriteForm model={model} path="/users" method="POST" label={t("access.create")}
    blocked={!options.ready} localized onSaved={result => setToken(result.bootstrapToken)}
    // ADR 0056 §5: usuário sem grupo/permissão não loga. O convite sempre é
    // emitido, então criar sem vínculo gera um código que não ativa — e um
    // vínculo só "Todo o tenant" não cria empresa para o usuário
    // (COMPANY_NOT_ALLOWED). O envio só passa com ao menos um grupo escolhido
    // tendo empresa definida (cartão rHzseC4U).
    validate={data => {
      const selected = data.getAll("group");
      if (!selected.length) return {
        message: t("access.groups_required"),
        focus: () => (groupFieldset.current?.querySelector("input[name=group]") || groupFieldset.current)?.focus(),
      };
      // Basta UM grupo marcado com empresa definida: os demais podem ficar em
      // "Todo o tenant" (vínculo global), desde que um dê empresa ao usuário.
      const hasCompany = selected.some((groupId) => Boolean(data.get("company:" + groupId)));
      if (!hasCompany) return {
        message: t("access.groups_company_required"),
        focus: () => groupFieldset.current?.querySelector('select[name="company:' + selected[0] + '"]')?.focus(),
      };
    }}
    payload={data => ({
      name: data.get("name").trim(),
      email: data.get("email").trim(),
      financeScope: data.get("financeScope"),
      financeCompanyIds: financeScopePayload(data).companyIds,
      groups: data.getAll("group").map(groupId => ({
        groupId, ...(data.get("company:" + groupId) && { companyId: data.get("company:" + groupId) }),
      })),
    })}>
    <label>{t("access.name")}<Input name="name" required /></label>
    <label>{t("access.email")}<Input name="email" type="email" required /></label>
    <FinanceFields options={options} />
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

function ConfirmAction({ model, action, path, method = "POST", version, destructive = false, blockedReason, reasonId }) {
  const t = useLifecycleMessages();
  const label = t("access." + action);
  // Ação bloqueada: botão focável com aria-disabled (leitor de tela anuncia o
  // motivo via aria-describedby) e sem handler, então o clique não tem efeito
  // e nenhum POST é emitido.
  if (blockedReason) {
    return <span class="grid gap-1">
      <Button type="button" variant="outline" className="opacity-60" aria-disabled="true"
        aria-describedby={reasonId}>{label}</Button>
      <span id={reasonId} class="text-xs text-muted-foreground">{blockedReason}</span>
    </span>;
  }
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
  return <WriteForm model={model} path={path + "/reset-password"} method="POST" label={t("access.reset_save")} localized
    validate={data => passwordPolicyViolated(data.get("password"))
      ? { field: "password", message: t("access.error.PASSWORD_POLICY") }
      : data.get("password") !== data.get("password_confirmation")
        ? { field: "password_confirmation", message: t("access.error.PASSWORD_MISMATCH") }
        : undefined}
    payload={data => ({ password: data.get("password"), version: user.version })}>
    <label>{t("access.new_password")}<Input name="password" type="password" autocomplete="new-password" required /></label>
    <label>{t("access.confirm_password")}<Input name="password_confirmation" type="password" autocomplete="new-password" required /></label>
  </WriteForm>;
}

function UserActions({ model, user }) {
  const t = useLifecycleMessages();
  const path = "/users/" + part(user.id);
  const name = user.name || user.email;
  // Cartões T432VKLn/HNqs8iAI: convite de usuário pendente sem grupo não ativa
  // (ADR 0056 §4), então reenviar só emitiria outro código inutilizável. O
  // detalhe do usuário já devolve os vínculos e exige apenas identity.user:read.
  const pending = user.status === "pending_auth";
  const detail = useQuery(readOptions(model, path, pending));
  const groups = detail.isSuccess && Array.isArray(detail.data.groups) ? detail.data.groups : null;
  const blockedKey = groups?.length === 0 ? "access.resend_blocked"
    : groups?.every((link) => link?.groupId && !link.companyId) ? "access.resend_tenant_only" : null;
  return <div class="flex flex-wrap gap-2">
    {Number.isInteger(user.version) && <Modal label={t("access.edit_user")} title={t("access.edit_title", { name })}>
      <WriteForm model={model} path={path} method="PATCH" label={t("access.save_name")} localized
        payload={data => ({ name: data.get("name").trim(), version: user.version })}>
        <label>{t("access.name")}<Input key={user.version} name="name" defaultValue={user.name} required pattern={".*\\S.*"} /></label>
      </WriteForm>
      <EditFinanceScope model={model} userId={user.id} />
    </Modal>}
    {Number.isInteger(user.version) && user.status !== "pending_auth" &&
      <Modal label={t("access.reset_password")} title={t("access.reset_title", { name })}>
        <p>{t("access.reset_notice")}</p>
        <ResetPassword model={model} user={user} path={path} />
        <DialogClose asChild><Button type="button" variant="outline">{t("access.close")}</Button></DialogClose>
      </Modal>}
    {Number.isInteger(user.version) && (user.status === "active" || user.status === "disabled") &&
      <ConfirmAction model={model} action={user.status === "disabled" ? "reactivate" : "deactivate"}
        path={path + (user.status === "disabled" ? "/reactivate" : "/deactivate")} version={user.version}
        destructive={user.status === "active"} />}
    {pending && !detail.isPending &&
      <ConfirmAction model={model} action="resend" path={path + "/resend-invite"}
        blockedReason={blockedKey ? t(blockedKey) : undefined}
        reasonId={"resend-blocked-" + user.id} />}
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
