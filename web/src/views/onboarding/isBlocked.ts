import type { PermissionReport_Serialize } from "@src/bindings";

export function isBlocked(r: PermissionReport_Serialize): boolean {
  return r.missing.some((p) => p.required && !p.granted);
}
