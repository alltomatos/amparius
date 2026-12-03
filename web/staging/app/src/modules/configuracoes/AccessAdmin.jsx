import { useEffect, useRef, useState } from "preact/hooks";
import { QueryClientProvider, useQuery, useQueryClient } from "@tanstack/preact-query";
import { Button } from "../../components/ui/button.jsx";
import { Input } from "../../components/ui/input.jsx";
import { Card, CardContent } from "../../components/ui/card.jsx";
import { getQueryClient } from "../../tenant/query.js";
import { accessError, accessRequest, accessScope } from "./access-api.js";
import { canAccess } from "./access-route.js";

const groupsPath = "/groups";
const part = encodeURIComponent;

export default function AccessAdmin({ ctx }) {
  const user = ctx.session.currentUser?.();
  const scope = canAccess(user) && accessScope(ctx);
  if (!scope) return <p role="alert">403 — Acesso negado.</p>;
  const key = ["identity.access", scope.tenantId, scope.userId, scope.companyId];
  const model = { ctx, key, scope, can: (permission) => canAccess(user, "identity." + permission) };
  return (
    <QueryClientProvider client={getQueryClient()}>
      <Admin key={JSON.stringify(key)} model={model} />
    </QueryClientProvider>
  );
}

function requestInScope(model, path, permission, options) {
  const current = accessScope(model.ctx);
  const user = model.ctx.session.currentUser?.();
  if (!current || !canAccess(user) || !canAccess(user, "identity." + permission) ||
      Object.keys(model.scope).some((key) => model.scope[key] !== current[key])) {
    throw Object.assign(new Error("Escopo ou concess?o alterados"), { status: 403 });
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
  return useQuery({
    queryKey: [...model.key, path],
    queryFn: ({ signal }) => requestInScope(model, path, permissionFor(path, "read"), { signal }),
    enabled,
  });
}

function ReadState({ query, children }) {
  if (query.isError) return <div><p role="alert">{accessError(query.error)}</p>
    <Button type="button" onClick={() => query.refetch()}>Atualizar</Button></div>;
  if (query.isPending) return <p role="status">Carregando…</p>;
  return children(query.data);
}

function WriteForm({ model, path, method, payload, children, label, allowRemoval = false }) {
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
      await requestInScope(model, path, permissionFor(path, "write"), {
        method: requestMethod,
        idempotencyKey: retry.current.idempotencyKey,
        body,
        signal: controller.signal,
      });
      if (controller.signal.aborted) return;
      retry.current = null;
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

function Admin({ model }) {
  const groups = useRead(model, groupsPath);
  const [groupId, selectGroup] = useState("");
  const heading = useRef(null);
  useEffect(() => heading.current?.focus(), []);
  return (
    <section class="mx-auto grid w-full max-w-[1000px] gap-4">
      <a href="#/settings/navigation">Configurações</a>
      <h1 ref={heading} tabIndex={-1} class="text-xl font-semibold">Administração de acessos</h1>
      <ReadState query={groups}>{({ items }) => <>
        <label>Grupo
          <select class="block w-full rounded-md border bg-background p-2" value={groupId}
            onChange={(event) => selectGroup(event.currentTarget.value)}>
            <option value="">Selecione um grupo</option>
            {items.map((group) => <option key={group.id} value={group.id}>{group.name} ({group.code})</option>)}
          </select>
        </label>
        {!items.length && <p>Nenhum grupo cadastrado.</p>}
        {model.can("group:write") && <WriteForm model={model} path={groupsPath} method="POST"
          payload={(data) => ({ code: data.get("code").trim(), name: data.get("name").trim() })}
          label="Criar grupo">
          <label>Código do novo grupo<Input name="code" required /></label>
          <label>Nome do novo grupo<Input name="name" required /></label>
        </WriteForm>}
        {groupId && <GroupDetail key={groupId} model={model} groupId={groupId} />}
        {(model.can("user:read") || model.can("user_group:read")) &&
          <UserLinks model={model} groups={items} />}
      </>}</ReadState>
    </section>
  );
}

function GroupDetail({ model, groupId }) {
  const path = groupsPath + "/" + part(groupId);
  const detail = useRead(model, path);
  return <Card><CardContent className="grid gap-4">
    <ReadState query={detail}>{(group) => <>
      <h2 class="font-semibold">{group.name}</h2>
      <p>Código: {group.code} · Versão: {group.version}{group.systemGroup && " · Grupo de sistema"}</p>
      {model.can("group:write") && !group.systemGroup &&
        <WriteForm model={model} path={path} method="PATCH" label="Salvar nome"
          payload={(data) => ({ name: data.get("name").trim(), version: group.version })}>
          <label>Nome do grupo<Input key={group.version} name="name" defaultValue={group.name} required /></label>
        </WriteForm>}
      {model.can("group_permission:read") && <Permissions model={model} path={path + "/permissions"} systemGroup={group.systemGroup} />}
    </>}</ReadState>
  </CardContent></Card>;
}

function Permissions({ model, path, systemGroup }) {
  const query = useRead(model, path);
  return <section class="grid gap-2">
    <h3 class="font-semibold">Permissões do grupo</h3>
    <ReadState query={query}>{({ items, version }) => <>
      {items.length ? <ul>{items.map((item) => <li key={item.id}>
        {item.moduleCode}:{item.action} · {item.recordScope} · {item.companyId ?? "Todo o tenant"}
      </li>)}</ul> : <p>Nenhuma permissão cadastrada.</p>}
      {model.can("group_permission:write") && !systemGroup &&
        <PermissionEditor key={version} model={model} path={path} version={version} items={items} />}
    </>}</ReadState>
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
      <label>ID da empresa (opcional)<Input name={"company" + item.row} defaultValue={item.companyId ?? ""} /></label>
      <p>Alcance: Todos os registros</p>
      <Button type="button" variant="outline" aria-label={"Remover permissão " + (index + 1)}
        onClick={() => setRows(rows.filter((row) => row.row !== item.row))}>Remover</Button>
    </fieldset>)}
    <Button type="button" variant="outline" onClick={() => {
      setRows([...rows, { row: next.current++ }]);
    }}>Adicionar permissão</Button>
  </WriteForm>;
}

function UserLinks({ model, groups }) {
  const [userId, selectUser] = useState("");
  const [groupId, selectGroup] = useState("");
  const listUsers = model.can("user:read");
  const users = useRead(model, "/users?limit=200", listUsers);
  const path = "/users/" + part(userId) + "/groups";
  const canReadLinks = model.can("user_group:read");
  const links = useRead(model, path, canReadLinks && Boolean(userId));
  return <Card><CardContent className="grid gap-2">
    <h2 class="font-semibold">Vínculos de usuários</h2>
    {listUsers && <ReadState query={users}>{({ items }) => <label>Usuário
      <select value={userId} onChange={(event) => selectUser(event.currentTarget.value)}>
        <option value="">Selecione um usuário</option>
        {items.map((user) => <option key={user.id} value={user.id}>{user.name} ({user.email})</option>)}
      </select>
    </label>}</ReadState>}
    {canReadLinks && <form onSubmit={(event) => {
      event.preventDefault();
      selectUser(new FormData(event.currentTarget).get("userId").trim());
    }}>
      <label>ID do usuário<Input name="userId" required pattern="[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}" /></label>
      <Button type="submit">Consultar vínculos</Button>
    </form>}
    {canReadLinks && userId && <ReadState query={links}>{({ items }) => <>
      {items.length ? <ul>{items.map((item) => <li key={item.groupId}>
        {item.groupName} · {item.companyId ?? "Todo o tenant"}
      </li>)}</ul> : <p>Nenhum vínculo cadastrado.</p>}
      {model.can("user_group:write") && <>
        <label>Grupo do vínculo
          <select value={groupId} onChange={(event) => selectGroup(event.currentTarget.value)}>
            <option value="">Selecione um grupo</option>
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
    </>}</ReadState>}
  </CardContent></Card>;
}
