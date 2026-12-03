export const accessRoute = "#/settings/access";

export function canAccess(user, permission = "identity.group:read") {
  return Boolean(user?.id && user.companyId && Array.isArray(user.effectivePermissions) &&
    user.effectivePermissions.includes(permission));
}
