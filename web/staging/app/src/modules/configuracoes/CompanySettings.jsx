// Configurações > Empresa (#260 FIN-UI-00, sub-fatia de frontend).
//
// Dois estados, decididos pelo servidor:
//   - `GET /v1/identity/company` responde `hasCompany:false` → sessão restrita
//     (tenant sem matriz apta). Quem tem `identity.company:write` vê o
//     formulário obrigatório da matriz; quem não tem vê o aviso de pedir a um
//     administrador. Os demais módulos seguem bloqueados pelo servidor (409
//     TENANT_COMPANY_NOT_REGISTERED) e a rota é presa nesta tela pelo gate de
//     `company-gate.js`.
//   - `hasCompany:true` → matriz e filiais: a matriz vem do próprio servidor
//     (empresa ativa em GET /v1/companies, CNPJ já mascarado) e a filial é
//     cadastrada sob ela. Não há rota de leitura de estabelecimentos no
//     contrato atual; a tela não inventa lista nem estado local.
//
// Nenhuma decisão de autorização mora aqui: as permissões vêm de
// `user.effectivePermissions` só para escolher o que desenhar, e toda escrita
// falha fechada no servidor com mensagem própria do catálogo.
import { useEffect, useRef, useState } from "preact/hooks";
import { useMessages } from "../../i18n.js";
import messages from "./company.pt-BR.json";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "../../components/ui/card.jsx";
import { Button } from "../../components/ui/button.jsx";
import { Input } from "../../components/ui/input.jsx";
import { Label } from "../../components/ui/label.jsx";
import { companyErrorKey, companyStatus, listLinkedCompanies, registerCompany, registerEstablishment } from "./company-api.js";
import { documentDigits, formatDocument, isValidDocument, sameRoot } from "./company-cnpj.js";

const KINDS = ["funeral", "cemetery", "floriculture"];

export function hasCompanyPermission(user, action = "read") {
  return Boolean(user?.id && Array.isArray(user.effectivePermissions) &&
    user.effectivePermissions.includes("identity.company:" + action));
}

function canSeeCompany(user) {
  return hasCompanyPermission(user, "read") || hasCompanyPermission(user, "write");
}

function newIdempotencyKey() {
  if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") return crypto.randomUUID();
  return "idem-" + Date.now().toString(36) + "-" + Math.random().toString(36).slice(2);
}

function valuesOf(form) {
  const data = new FormData(form);
  const text = (name) => String(data.get(name) || "").trim();
  return {
    document: text("document"), name: text("name"), kind: text("kind"),
    establishmentDocument: text("establishmentDocument"), establishmentName: text("establishmentName"),
    street: text("street"), number: text("number"), city: text("city"), state: text("state"), zip: text("zip"),
  };
}

function zipLength(value) {
  return String(value || "").replace(/\D/g, "").length;
}

function errorCode(error) {
  return error?.status ? "HTTP_" + error.status : "NETWORK";
}

function ErrorNote({ t, error }) {
  return <p role="alert">{t("company.error." + companyErrorKey(error))}</p>;
}

function CnpjInput({ id, name, label, hint, required = false }) {
  return (
    <div class="grid gap-1.5">
      <Label for={id}>{label}</Label>
      <Input id={id} name={name} autocomplete="off" maxlength={18} required={required}
        onInput={(event) => { event.currentTarget.value = formatDocument(event.currentTarget.value); }} />
      {hint && <p class="text-xs text-muted-foreground">{hint}</p>}
    </div>
  );
}

function MatrizForm({ ctx, onCreated }) {
  const t = useMessages(messages);
  const attempt = useRef({ fingerprint: "", key: "" });
  const active = useRef(null);
  const [state, setState] = useState({});
  useEffect(() => () => active.current?.abort(), []);

  function invalid(values) {
    if (!isValidDocument(values.document)) return { field: "document", message: t("company.error.document") };
    if (!values.name) return { field: "name", message: t("company.error.name") };
    if (!KINDS.includes(values.kind)) return { field: "kind", message: t("company.error.kind") };
    if (values.establishmentDocument && !isValidDocument(values.establishmentDocument)) {
      return { field: "establishmentDocument", message: t("company.error.establishment_document") };
    }
    if (values.establishmentDocument && !sameRoot(values.document, values.establishmentDocument)) {
      return { field: "establishmentDocument", message: t("company.error.document_root") };
    }
    if (values.zip && zipLength(values.zip) !== 8) return { field: "zip", message: t("company.error.zip") };
    return null;
  }

  async function submit(event) {
    event.preventDefault();
    if (state.pending) return;
    const form = event.currentTarget;
    const values = valuesOf(form);
    const failure = invalid(values);
    if (failure) {
      setState({ validation: failure });
      form.elements.namedItem(failure.field)?.focus();
      return;
    }
    const body = {
      document: documentDigits(values.document),
      name: values.name,
      kind: values.kind,
      establishmentDocument: documentDigits(values.establishmentDocument),
      establishmentName: values.establishmentName,
      street: values.street, number: values.number, city: values.city,
      state: values.state, zip: values.zip,
    };
    // Mesma Idempotency-Key enquanto o corpo não muda: um retry de rede não
    // duplica a empresa, e alterar qualquer campo gera outra tentativa.
    const fingerprint = JSON.stringify(body);
    if (attempt.current.fingerprint !== fingerprint) {
      attempt.current = { fingerprint, key: newIdempotencyKey() };
    }
    const controller = new AbortController();
    active.current = controller;
    setState({ pending: true });
    try {
      const result = await registerCompany(ctx, body, attempt.current.key, controller.signal);
      if (controller.signal.aborted) return;
      attempt.current = { fingerprint: "", key: "" };
      setState({});
      onCreated(result, values);
    } catch (error) {
      if (!controller.signal.aborted) setState({ error });
    } finally {
      active.current = null;
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("company.form.heading")}</CardTitle>
        <CardDescription>{t("company.form.description")}</CardDescription>
      </CardHeader>
      <CardContent>
        <form class="grid gap-4" onSubmit={submit} onInput={state.validation ? () => setState({}) : undefined} noValidate>
          <fieldset class="grid gap-4" disabled={state.pending}>
            <div class="grid gap-4 sm:grid-cols-2">
              <CnpjInput id="company-document" name="document" label={t("company.form.document")} required />
              <div class="grid gap-1.5">
                <Label for="company-name">{t("company.form.name")}</Label>
                <Input id="company-name" name="name" autocomplete="organization" required />
              </div>
              <div class="grid gap-1.5">
                <Label for="company-kind">{t("company.form.kind")}</Label>
                <select id="company-kind" name="kind" required
                  class="h-9 w-full rounded-md border border-input bg-background px-3 text-sm">
                  <option value="">{t("company.form.kind_placeholder")}</option>
                  {KINDS.map((kind) => <option key={kind} value={kind}>{t("company.kind." + kind)}</option>)}
                </select>
              </div>
              <CnpjInput id="company-establishment-document" name="establishmentDocument"
                label={t("company.form.establishment_document")}
                hint={t("company.form.establishment_document_hint")} />
              <div class="grid gap-1.5">
                <Label for="company-establishment-name">{t("company.form.establishment_name")}</Label>
                <Input id="company-establishment-name" name="establishmentName" autocomplete="off"
                  placeholder={t("company.form.establishment_name_hint")} />
              </div>
            </div>
            <div class="grid gap-4 sm:grid-cols-3">
              <div class="grid gap-1.5 sm:col-span-2">
                <Label for="company-street">{t("company.form.street")}</Label>
                <Input id="company-street" name="street" autocomplete="address-line1" />
              </div>
              <div class="grid gap-1.5">
                <Label for="company-number">{t("company.form.number")}</Label>
                <Input id="company-number" name="number" autocomplete="off" />
              </div>
              <div class="grid gap-1.5">
                <Label for="company-city">{t("company.form.city")}</Label>
                <Input id="company-city" name="city" autocomplete="address-level2" />
              </div>
              <div class="grid gap-1.5">
                <Label for="company-state">{t("company.form.state")}</Label>
                <Input id="company-state" name="state" autocomplete="address-level1" maxlength={2} />
              </div>
              <div class="grid gap-1.5">
                <Label for="company-zip">{t("company.form.zip")}</Label>
                <Input id="company-zip" name="zip" autocomplete="postal-code" inputMode="numeric" maxlength={9} />
              </div>
            </div>
            <div>
              <Button type="submit">{state.pending ? t("company.form.sending") : t("company.form.submit")}</Button>
            </div>
          </fieldset>
          {state.validation && <p role="alert">{state.validation.message}</p>}
          {state.error && <ErrorNote t={t} error={state.error} />}
        </form>
      </CardContent>
    </Card>
  );
}

function BranchForm({ ctx, companyId, matrixDocument }) {
  const t = useMessages(messages);
  const attempt = useRef({ fingerprint: "", key: "" });
  const active = useRef(null);
  const [state, setState] = useState({});
  useEffect(() => () => active.current?.abort(), []);

  function invalid(values) {
    if (!isValidDocument(values.document)) return { field: "document", message: t("company.error.document") };
    if (!values.name) return { field: "name", message: t("company.error.name") };
    if (matrixDocument && !sameRoot(matrixDocument, values.document)) {
      return { field: "document", message: t("company.error.branch_root") };
    }
    if (values.zip && zipLength(values.zip) !== 8) return { field: "zip", message: t("company.error.zip") };
    return null;
  }

  async function submit(event) {
    event.preventDefault();
    if (state.pending) return;
    const form = event.currentTarget;
    const values = valuesOf(form);
    const failure = invalid(values);
    if (failure) {
      setState({ validation: failure });
      form.elements.namedItem(failure.field)?.focus();
      return;
    }
    const body = {
      document: documentDigits(values.document),
      name: values.name,
      street: values.street, number: values.number, city: values.city,
      state: values.state, zip: values.zip,
    };
    const fingerprint = JSON.stringify([companyId, body]);
    if (attempt.current.fingerprint !== fingerprint) {
      attempt.current = { fingerprint, key: newIdempotencyKey() };
    }
    const controller = new AbortController();
    active.current = controller;
    setState({ pending: true });
    try {
      await registerEstablishment(ctx, companyId, body, attempt.current.key, controller.signal);
      if (controller.signal.aborted) return;
      attempt.current = { fingerprint: "", key: "" };
      form.reset();
      setState({ saved: true });
    } catch (error) {
      if (!controller.signal.aborted) setState({ error });
    } finally {
      active.current = null;
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("company.branch.heading")}</CardTitle>
        <CardDescription>{t("company.branch.description")}</CardDescription>
      </CardHeader>
      <CardContent class="grid gap-3">
        <p class="text-sm text-muted-foreground">{t("company.branch.list_unavailable")}</p>
        <form class="grid gap-4" onSubmit={submit} onInput={state.validation || state.saved ? () => setState({}) : undefined} noValidate>
          <fieldset class="grid gap-4" disabled={state.pending}>
            <div class="grid gap-4 sm:grid-cols-2">
              <CnpjInput id="branch-document" name="document" label={t("company.branch.document")} required />
              <div class="grid gap-1.5">
                <Label for="branch-name">{t("company.branch.name")}</Label>
                <Input id="branch-name" name="name" autocomplete="organization" required />
              </div>
            </div>
            <div class="grid gap-4 sm:grid-cols-3">
              <div class="grid gap-1.5 sm:col-span-2">
                <Label for="branch-street">{t("company.form.street")}</Label>
                <Input id="branch-street" name="street" autocomplete="address-line1" />
              </div>
              <div class="grid gap-1.5">
                <Label for="branch-number">{t("company.form.number")}</Label>
                <Input id="branch-number" name="number" autocomplete="off" />
              </div>
              <div class="grid gap-1.5">
                <Label for="branch-city">{t("company.form.city")}</Label>
                <Input id="branch-city" name="city" autocomplete="address-level2" />
              </div>
              <div class="grid gap-1.5">
                <Label for="branch-state">{t("company.form.state")}</Label>
                <Input id="branch-state" name="state" autocomplete="address-level1" maxlength={2} />
              </div>
              <div class="grid gap-1.5">
                <Label for="branch-zip">{t("company.form.zip")}</Label>
                <Input id="branch-zip" name="zip" autocomplete="postal-code" inputMode="numeric" maxlength={9} />
              </div>
            </div>
            <div>
              <Button type="submit">{state.pending ? t("company.form.sending") : t("company.branch.submit")}</Button>
            </div>
          </fieldset>
          {state.validation && <p role="alert">{state.validation.message}</p>}
          {state.saved && <p role="status">{t("company.branch.saved")}</p>}
          {state.error && <ErrorNote t={t} error={state.error} />}
        </form>
      </CardContent>
    </Card>
  );
}

function MatrizCard({ t, matrix, created }) {
  const name = matrix?.name || created?.name || t("company.matrix.empty");
  const cnpj = created?.document
    ? formatDocument(created.document)
    : (matrix?.cnpj || t("company.matrix.empty"));
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("company.matrix.heading")}</CardTitle>
        <CardDescription>{t("company.matrix.description")}</CardDescription>
      </CardHeader>
      <CardContent class="grid gap-1 text-sm">
        <p><span class="text-muted-foreground">{t("company.matrix.name")}: </span>{name}</p>
        <p><span class="text-muted-foreground">{t("company.matrix.cnpj")}: </span>{cnpj}</p>
        <p><span class="text-muted-foreground">{t("company.matrix.status")}: </span>{t("company.matrix.active")}</p>
      </CardContent>
    </Card>
  );
}

export default function CompanySettings({ ctx, onPromoted }) {
  const t = useMessages(messages);
  const user = ctx.session.currentUser?.();
  const canWrite = hasCompanyPermission(user, "write");
  const [reload, setReload] = useState(0);
  const [status, setStatus] = useState({ status: "loading" });
  const [matrix, setMatrix] = useState(null);
  const [created, setCreated] = useState(null);
  const [promotion, setPromotion] = useState(null);

  useEffect(() => {
    if (!canSeeCompany(user)) return undefined;
    let active = true;
    const controller = new AbortController();
    setStatus({ status: "loading" });
    companyStatus(ctx, controller.signal)
      .then((hasCompany) => { if (active) setStatus({ status: "ready", hasCompany }); })
      .catch((error) => { if (active && !controller.signal.aborted) setStatus({ status: "error", error }); });
    return () => { active = false; controller.abort(); };
    // `reload` reconsulta só quando a pessoa pede "Tentar novamente".
  }, [ctx, reload]);

  useEffect(() => {
    if (status.status !== "ready" || !status.hasCompany) return undefined;
    const companyId = ctx.session.currentUser?.()?.companyId || "";
    if (!companyId) return undefined;
    let active = true;
    const controller = new AbortController();
    listLinkedCompanies(ctx, controller.signal)
      .then((items) => {
        if (!active) return;
        const item = items.find((entry) => entry.id === companyId);
        setMatrix(item ? { id: item.id, name: item.legalName || "", cnpj: item.cnpj || "" } : null);
      })
      .catch(() => { if (active) setMatrix(null); });
    return () => { active = false; controller.abort(); };
  }, [ctx, status]);

  if (!canSeeCompany(user)) return <p role="alert">{t("company.no_permission")}</p>;

  async function promote() {
    setPromotion({ status: "pending" });
    try {
      const result = await ctx.session.refreshNow();
      const companyId = (result?.user && result.user.companyId) || ctx.session.currentUser?.()?.companyId;
      if (!companyId) {
        // Sem promoção a sessão continua restrita; o cadastro já está gravado.
        setPromotion({ status: "error" });
        return;
      }
      setPromotion({ status: "done" });
      if (typeof onPromoted === "function") onPromoted(companyId);
    } catch {
      setPromotion({ status: "error" });
    }
  }

  function createdMatriz(result, values) {
    const companyId = result?.companyId || "";
    setCreated({ companyId, name: values.name, document: documentDigits(values.document) });
    setMatrix({ id: companyId, name: values.name, cnpj: "" });
    setStatus({ status: "ready", hasCompany: true });
    promote();
  }

  const companyId = ctx.session.currentUser?.()?.companyId || "";

  return (
    <section class="grid gap-4" aria-label={t("company.title")}>
      <h1 class="text-xl font-semibold tracking-tight">{t("company.title")}</h1>

      {status.status === "loading" && <p role="status">{t("company.loading")}</p>}

      {status.status === "error" && (
        <div class="grid gap-2">
          <p role="alert">{t("company.load_error", { code: errorCode(status.error) })}</p>
          <div><Button type="button" variant="outline" onClick={() => setReload((value) => value + 1)}>
            {t("company.retry")}
          </Button></div>
        </div>
      )}

      {status.status === "ready" && !status.hasCompany && (
        <>
          <div role="status" class="grid gap-1 rounded-md border border-destructive/40 bg-destructive/5 p-3 text-sm">
            <p class="font-medium">{t("company.blocked.title")}</p>
            <p>{t("company.blocked.body")}</p>
          </div>
          {canWrite
            ? <MatrizForm ctx={ctx} onCreated={createdMatriz} />
            : <Card><CardContent class="py-4"><p role="alert">{t("company.needs_admin")}</p></CardContent></Card>}
        </>
      )}

      {status.status === "ready" && status.hasCompany && (
        <>
          {promotion && (
            <div class="grid gap-2" aria-live="polite">
              {promotion.status === "pending" && <p role="status">{t("company.promote.pending")}</p>}
              {promotion.status === "done" && <p role="status">{t("company.promote.done")}</p>}
              {promotion.status === "error" && (
                <div class="grid justify-items-start gap-2">
                  <p role="alert">{t("company.promote.error")}</p>
                  <div class="flex flex-wrap gap-2">
                    <Button type="button" variant="outline" onClick={promote}>{t("company.promote.retry")}</Button>
                    <Button type="button" variant="ghost" asChild>
                      <a href="#/home">{t("company.promote.home")}</a>
                    </Button>
                  </div>
                </div>
              )}
              {promotion.status === "done" && (
                <div>
                  <Button type="button" variant="outline" asChild>
                    <a href="#/home">{t("company.promote.home")}</a>
                  </Button>
                </div>
              )}
            </div>
          )}
          <MatrizCard t={t} matrix={matrix} created={created} />
          {canWrite && (created?.companyId || companyId) && (
            <BranchForm ctx={ctx} companyId={created?.companyId || companyId}
              matrixDocument={created?.document || ""} />
          )}
        </>
      )}
    </section>
  );
}
