export const accessModuleId = "access_control";
export const accessRoute = "#/cadastros/grupos";
export const legacyAccessRoute = "#/settings/access";

export function canAccess(user, permission = "identity.group:read") {
  return Boolean(user?.id && user.companyId && Array.isArray(user.effectivePermissions) &&
    user.effectivePermissions.includes(permission));
}
