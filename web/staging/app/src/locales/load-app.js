const catalogs = {
  "pt-PT": () => import("./pt-PT.json"),
  "es-419": () => import("./es-419.json"),
};

export async function loadMessages(locale) {
  return Object.hasOwn(catalogs, locale) ? (await catalogs[locale]()).default : {};
}
