import { useEffect, useState } from "preact/hooks";
import { useContext } from "preact/hooks";
import { Language, translator } from "../../i18n.js";
import messages from "./categories.pt-BR.json";

export function useCategoryText() {
  const translate = translator(messages, useContext(Language).messages);
  return (key) => translate("finance.category." + key);
}

export function useCategoryOnline() {
  const [online, setOnline] = useState(() => navigator.onLine);
  useEffect(() => {
    const update = () => setOnline(navigator.onLine);
    window.addEventListener("online", update);
    window.addEventListener("offline", update);
    return () => {
      window.removeEventListener("online", update);
      window.removeEventListener("offline", update);
    };
  }, []);
  return online;
}

export function categoryError(error) {
  switch (error.code?.split(".").at(-1)) {
    case "FINANCE_CONFLICT": return "duplicate";
    case "VERSION_CONFLICT": return "version";
    case "CATEGORY_INACTIVE": return "inactiveError";
    case "TITLE_CANCELLED": return "cancelled";
  }
  return ({ 400: "validation", 403: "denied", 404: "missing" })[error.status] || "unavailable";
}
