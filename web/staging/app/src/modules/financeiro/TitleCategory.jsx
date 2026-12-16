import { useState } from "preact/hooks";
import { useQueryClient } from "@tanstack/preact-query";
import { Badge } from "../../components/ui/badge.jsx";
import { Button } from "../../components/ui/button.jsx";
import { CategoryDialog } from "./CategoryDialog.jsx";
import { CategoryFields } from "./CategoryFields.jsx";
import { useCategoryText } from "./categories.js";

const reasons = ["correcao_cadastro", "mudanca_classificacao", "categoria_desativada", "outro"];

function Reclassify({ ctx, title, close, trigger, update, refresh, disabled }) {
  const t = useCategoryText();
  const [category, setCategory] = useState("");
  const [label, setLabel] = useState("");
  const [reason, setReason] = useState("");
  const client = useQueryClient();
  const save = async (_, key) => {
    const result = await ctx.clientAPI.reclassifyTitle(title.id, {
      expected_version: title.version, category_id: category || null, reason_code: reason,
    }, key);
    update(result);
    void client.invalidateQueries({ queryKey: ["finance", "titles"] });
    void client.invalidateQueries({ queryKey: ["finance", "installments"] });
  };
  return <CategoryDialog title={t("reclassify")} description={t("reason")} close={close}
    trigger={trigger} save={save} onConflict={() => {
      void client.invalidateQueries({ queryKey: ["finance", "categories"] });
      void refresh();
    }}
    disabled={disabled || !reason || (category || null) === (title.category_id || null)}>
    <CategoryFields ctx={ctx} companyId={title.company_id || ctx.session.currentUser?.()?.companyId}
      direction={title.direction} value={category} onChange={(value, name) => { setCategory(value); setLabel(name); }} />
    <label class="grid gap-1">{t("reason")}
      <select required name="reason" class="rounded-md border bg-background p-2" value={reason} onChange={(event) => setReason(event.currentTarget.value)}>
        <option value="">{t("choose")}</option>
        {reasons.map((value) => <option key={value} value={value}>{t(value)}</option>)}
      </select>
    </label>
    <p>{t("from")}: {title.category_name || t("none")} → {t("to")}: {label || t("none")}</p>
  </CategoryDialog>;
}

export default function TitleCategory({ ctx, title, canWrite, online, update, refresh }) {
  const t = useCategoryText();
  const [dialog, setDialog] = useState(null);
  const blocked = !online || title.status === "cancelled";
  return <div class="flex flex-wrap items-center gap-2">
    <span>{t("category")}: {title.category_name || t("none")}</span>
    {title.category_status === "inactive" && <Badge variant="outline">{t("inactive")}</Badge>}
    {canWrite && <Button variant="outline" aria-disabled={blocked}
      title={title.status === "cancelled" ? t("cancelled") : !online ? t("offline") : undefined}
      onClick={(event) => { if (!blocked) setDialog({ trigger: event.currentTarget, title }); }}>{t("reclassify")}</Button>}
    {dialog && <Reclassify ctx={ctx} title={dialog.title} trigger={dialog.trigger}
      close={() => setDialog(null)} update={update} refresh={refresh}
      disabled={blocked || !canWrite || title.version !== dialog.title.version} />}
  </div>;
}
