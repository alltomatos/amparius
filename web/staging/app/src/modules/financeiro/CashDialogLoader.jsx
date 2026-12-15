import { useEffect, useState } from "preact/hooks";
import { useMessages } from "../../i18n.js";
import messages from "../../locales/finance.pt-BR.json";
import { Button } from "../../components/ui/button.jsx";

export function CashDialogLoader({ name, onClose, children }) {
  const [module, setModule] = useState(null);
  const [failed, setFailed] = useState(false);
  const t = useMessages(messages);
  useEffect(() => {
    let active = true;
    import("./CashDialogs.jsx").then(
      (loaded) => { if (active) setModule(loaded); },
      () => { if (active) setFailed(true); },
    );
    return () => { active = false; };
  }, []);
  if (module) return children(module[name]);
  if (failed) return <div>
    <p role="alert">{t("finance.tabs.load_error")}</p>
    <Button type="button" variant="outline" onClick={onClose}>{t("finance.payments.reverse.cancel")}</Button>
  </div>;
  return <p role="status">{t("finance.cash.loading")}</p>;
}
