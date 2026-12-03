const catalogs = {
  "pt-PT": () => import("./finance.pt-PT.json"),
  "es-419": () => import("./finance.es-419.json"),
};

export async function loadMessages(locale) {
  return Object.hasOwn(catalogs, locale) ? (await catalogs[locale]()).default : {};
}
