const catalogs = {
  "pt-PT": () => import("./login.pt-PT.json"),
  "es-419": () => import("./login.es-419.json"),
};

export async function loadMessages(locale) {
  return Object.hasOwn(catalogs, locale) ? (await catalogs[locale]()).default : {};
}
