import { useEffect, useRef, useState } from "preact/hooks";
import { QueryClientProvider, useQueries, useQuery, useQueryClient } from "@tanstack/preact-query";
import { Icon } from "../../components/icon.jsx";
import { MODULE_DEFS } from "../../modules.js";
import { MODULE_ICONS } from "../../icons.js";
import { Dialog, DialogContent, DialogTitle, DialogTrigger } from "../../components/ui/dialog.jsx";
import { Button } from "../../components/ui/button.jsx";
import { Input } from "../../components/ui/input.jsx";
import { Card, CardContent } from "../../components/ui/card.jsx";
import { getQueryClient } from "../../tenant/query.js";
import { accessError, accessRequest, accessScope, invitePath } from "./access-api.js";
import { accessModuleId, canAccess } from "./access-route.js";

const groupsPath = "/groups";
const part = encodeURIComponent;

export default function AccessAdmin({ ctx, activeTab = "grupos" }) {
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

function canInvite(user) {
  return canAccess(user, "identity:write") || Array.isArray(user?.roles) && user.roles.some((role) => role === "owner" || role === "admin");
}

function requestInScope(model, path, permission, options) {
  const current = accessScope(model.ctx);
  const user = model.ctx.session.currentUser?.();
  if (!current || !canAccess(user) || !(path === invitePath ? canInvite(user) : canAccess(user, "identity." + permission)) ||
      Object.keys(model.scope).some((key) => model.scope[key] !== current[key])) {
    throw Object.assign(new Error("Escopo ou concessão alterados"), { status: 403 });
  }
  return accessRequest(model.ctx, path, options);
}

function permissionFor(path, action) {
  if (path.endsWith("/permissions")) return "group_permission:" + action;
  if (path.startsWith("/users/")) return "user_group:" + action;
  if (path.startsWith("/users?")) return "user:" + action;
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

function WriteForm({ model, path, method, payload, children, label, allowRemoval = false, onSaved }) {
  const client = useQueryClient();
  const active = useRef(null);
  const retry = useRef(null);
  const [state, setState] = useState({});
  useEffect(() => () => active.current?.abort(), []);

  async function submit(event) {
    event.preventDefault();
    if (active.current || state.error?.status === 409) return;
    const body = payload(new FormData(event.currentTarget), event.submitter);
    const requestMethod = event.submitter?.value === "remove" ? "DELETE" : method;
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
      onSaved?.(result);
      setState({ saved: true });
      await client.invalidateQueries({ queryKey: model.key });
    } catch (error) {
      if (!controller.signal.aborted) setState({ error });
    } finally {
      active.current = null;
    }
  }

  return (
    <form class="grid gap-2" onSubmit={submit}>
      <fieldset class="grid gap-2" disabled={state.pending || state.error?.status === 409}>
        {children}
        <Button type="submit">{label}</Button>
        {allowRemoval && <Button type="submit" value="remove" variant="destructive">Remover vínculo</Button>}
      </fieldset>
      {state.pending && <p role="status">Salvando…</p>}
      {state.saved && <p role="status">Alteração salva.</p>}
      {state.error && <p role="alert">{accessError(state.error)}</p>}
      {state.error?.status === 409 && <Button type="button" onClick={async () => {
        await client.invalidateQueries({ queryKey: model.key });
        setState({});
      }}>Atualizar dados</Button>}
    </form>
  );
}

const tabs = [
  { id: "menus", label: "Menus", icon: "menus" },
  { id: "usuarios", label: "Usuários", icon: "user" },
  { id: "grupos", label: "Departamentos", icon: "users" },
];

function Modal({ label, title, icon, children }) {
  return <Dialog>
    <DialogTrigger asChild>
      <Button type="button" variant={icon ? "default" : "outline"}
        className={icon ? "min-h-11 active:bg-primary/80" : "h-auto min-h-9 max-w-full whitespace-normal break-words text-left"}>
        {icon && <Icon name={icon} />}{label}
      </Button>
    </DialogTrigger>
    <DialogContent aria-describedby={undefined} className="max-h-[85dvh] overflow-y-auto">
      <DialogTitle className="break-words pr-6">{title}</DialogTitle>
      {children}
    </DialogContent>
  </Dialog>;
}

function Admin({ model, tab }) {
  const page = tabs.find((item) => item.id === tab) ?? tabs[2];
  const heading = useRef(null);
  useEffect(() => heading.current?.focus(), []);
  return <section class="mx-auto grid w-full min-w-0 max-w-[1000px] gap-4">
    <nav aria-label="Cadastros" class="flex flex-wrap gap-2">
      {tabs.map(({ id, label, icon }) => <Button key={id} asChild variant={page.id === id ? "default" : "outline"}>
        <a href={"#/cadastros/" + id} aria-current={page.id === id ? "page" : undefined}>
          <Icon name={icon} />{label}
        </a>
      </Button>)}
    </nav>
    <h1 ref={heading} tabIndex={-1} class="text-xl font-semibold">{page.label}</h1>
    {page.id === "menus" ? <MenuCatalog /> :
      page.id === "usuarios" ? <UserDirectory model={model} /> : <Groups model={model} />}
  </section>;
}

function MenuCatalog() {
  return <Card><CardContent className="grid gap-4">
    <p class="text-sm text-muted-foreground">Catálogo fixo do client web, somente para consulta. A ordem e as rotas mostram a estrutura do aplicativo. Os menus disponíveis para cada usuário dependem das licenças e permissões.</p>
    <ol class="divide-y">
      {MODULE_DEFS.map((module, index) => <li key={module.id} class="grid gap-2 py-3">
        <div class="flex flex-wrap items-center gap-2">
          <span>{index + 1}.</span><Icon name={MODULE_ICONS[module.id]} />
          <strong>{module.label}</strong>
          <code class="text-sm">{module.route ?? "#/m/" + module.id}</code>
        </div>
        {module.id === accessModuleId && <ol class="grid gap-2 pl-6">
          {tabs.map(({ id, label, icon }, order) => <li key={id} class="flex flex-wrap items-center gap-2">
            <span>{order + 1}.</span><Icon name={icon} />{label}
            <code class="text-sm">#/cadastros/{id}</code>
          </li>)}
        </ol>}
      </li>)}
    </ol>
  </CardContent></Card>;
}

function matches(search, ...values) {
  return values.some((value) => value?.toLocaleLowerCase().includes(search.trim().toLocaleLowerCase()));
}

function Groups({ model }) {
  const groups = useRead(model, groupsPath);
  const [search, setSearch] = useState("");
  return <Card><CardContent className="grid gap-4">
    <div class="flex flex-wrap items-end justify-between gap-3">
      <label class="grid gap-1">Buscar departamentos
        <Input type="search" value={search} onInput={(event) => setSearch(event.currentTarget.value)} />
      </label>
      {model.can("group:write") && <Modal label="Novo departamento" title="Novo departamento" icon="plus">
        <WriteForm model={model} path={groupsPath} method="POST"
          payload={(data) => ({ code: data.get("code").trim(), name: data.get("name").trim() })}
          label="Criar departamento">
          <label>Código<Input name="code" required /></label>
          <label>Nome<Input name="name" required /></label>
        </WriteForm>
      </Modal>}
    </div>
    <ReadState query={groups}>{({ items }) => {
      const results = items.filter((group) => matches(search, group.name, group.code));
      if (!results.length) return <p role="status">{items.length ? "Nenhum departamento corresponde à busca." : "Nenhum departamento cadastrado."}</p>;
      return <ul class="divide-y">{results.map((group) => <li key={group.id}
        class="flex flex-wrap items-center justify-between gap-3 py-3">
        <div class="min-w-0 break-words">
          <strong>{group.name}</strong>
          <p class="text-sm text-muted-foreground">{group.code}{group.systemGroup && " · Departamento de sistema"}</p>
          <p class="text-sm text-muted-foreground">Usuários vinculados: total indisponível</p>
        </div>
        <Modal label={"Detalhes de " + group.name} title={group.name}>
          <GroupDetail model={model} groupId={group.id} />
        </Modal>
      </li>)}</ul>;
    }}</ReadState>
  </CardContent></Card>;
}

function GroupDetail({ model, groupId }) {
  const path = groupsPath + "/" + part(groupId);
  const detail = useRead(model, path);
  return <Card><CardContent className="grid gap-4">
    <ReadState query={detail}>{(group) => <>

      <p>Código: {group.code} · Versão: {group.version}{group.systemGroup && " · Departamento de sistema"}</p>
      {model.can("group:write") && !group.systemGroup &&
        <WriteForm model={model} path={path} method="PATCH" label="Salvar nome"
          payload={(data) => ({ name: data.get("name").trim(), version: group.version })}>
          <label>Nome do departamento<Input key={group.version} name="name" defaultValue={group.name} required /></label>
        </WriteForm>}
      {model.can("group_permission:read") && <Permissions model={model} path={path + "/permissions"} systemGroup={group.systemGroup} />}
    </>}</ReadState>
  </CardContent></Card>;
}

function Permissions({ model, path, systemGroup }) {
  const query = useRead(model, path);
  return <section class="grid gap-2">
    <h3 class="font-semibold">Permissões do departamento</h3>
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

function UserDirectory({ model }) {
  const canList = model.can("user:read");
  const canReadLinks = model.can("user_group:read");
  const users = useRead(model, "/users?limit=200", canList);
  const groups = useRead(model, groupsPath, canList && canReadLinks);
  return <Card><CardContent className="grid gap-4">
    {canInvite(model.ctx.session.currentUser?.()) && <div class="flex justify-end">
      <Modal label="Novo usuário" title="Convidar usuário" icon="user-plus">
        <InviteUser model={model} />
      </Modal>
    </div>}
    {canList
      ? <ReadState query={users}>{({ items }) => <UserList model={model} users={items} groups={groups} />}</ReadState>
      : <p role="status">A listagem de usuários exige permissão de leitura de usuários.</p>}
  </CardContent></Card>;
}

function InviteUser({ model }) {
  const [invitation, setInvitation] = useState(null);
  const code = useRef(null);
  useEffect(() => code.current?.focus(), [invitation]);
  if (invitation) return <div class="grid gap-2">
    <p role="status">Convite criado. Copie o código antes de fechar e entregue-o ao convidado por um canal seguro.</p>
    <label>Código de ativação
      <Input ref={code} readOnly value={invitation.bootstrapToken} />
    </label>
  </div>;
  return <>
    <p class="text-sm text-muted-foreground">Crie um convite para a empresa ativa. A entrega do código de ativação é manual.</p>
    <WriteForm model={model} path={invitePath} method="POST" label="Gerar convite"
      onSaved={setInvitation} payload={(data) => ({
        name: data.get("name").trim(),
        email: data.get("email").trim(),
        roleCodes: [data.get("role").trim()],
        companyIds: [model.scope.companyId],
      })}>
      <label>Nome<Input name="name" required /></label>
      <label>E-mail<Input name="email" type="email" required /></label>
      <label>Código do papel<Input name="role" required pattern={".*\\S.*"} /></label>
    </WriteForm>
  </>;
}

const pageSize = 12;
const userGroupsPath = (userId) => "/users/" + part(userId) + "/groups";

function UserList({ model, users, groups }) {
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
          {statuses.map((value) => <option key={value} value={value}>{statusLabel(value)}</option>)}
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
        <span class="rounded-full border px-2 py-1 text-xs">{statusLabel(user.status)}</span>
        {canReadLinks && <Modal label={"Gerenciar vínculos de " + name} title={name}>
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

function statusLabel(status) {
  return ({ active: "Ativo", inactive: "Inativo", suspended: "Suspenso", pending_auth: "Aguardando ativação" })[status] ?? status ?? "Indisponível";
}

function UserLinks({ model, groups, userId }) {
  const [groupId, selectGroup] = useState("");
  const path = userGroupsPath(userId);
  const links = useRead(model, path);
  return <ReadState query={links}>{({ items }) => <>
      {items.length ? <ul>{items.map((item) => <li key={item.groupId} class="mb-2 rounded-md border px-3 py-2 text-sm">
        {item.groupName} · {companyLabel(model, item.companyId)}
      </li>)}</ul> : <p>Nenhum vínculo cadastrado.</p>}
      {model.can("user_group:write") && <>
        <label>Departamento do vínculo
          <select value={groupId} onChange={(event) => selectGroup(event.currentTarget.value)}>
            <option value="">Selecione um departamento</option>
            {groups.map((group) => <option key={group.id} value={group.id}>{group.name}</option>)}
          </select>
        </label>
        {groupId && <WriteForm key={path + groupId} model={model} path={path + "/" + part(groupId)} method="PUT"
          payload={(data, submitter) => submitter?.value === "remove" ? undefined : { companyId: data.get("company") || null }}
          label="Salvar vínculo" allowRemoval={items.some((item) => item.groupId === groupId)}>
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
