// Typed access to catalog.gen.json (generated from docs/api/openapi.yaml).
import raw from "./catalog.gen.json";

export type Role = "ADMIN" | "PRINCIPAL" | "TEACHER" | "ACCOUNTANT" | "STAFF" | "PARENT" | "STUDENT";
export const ROLES: Role[] = ["ADMIN", "PRINCIPAL", "TEACHER", "ACCOUNTANT", "STAFF", "PARENT", "STUDENT"];

export interface Param { name: string; in: "path" | "query" | "header"; required: boolean; description: string; type: string }
export interface Operation {
  key: string; method: string; path: string; tag: string; summary: string; description: string;
  roles: Role[]; staffPermission: string | null; public: boolean; params: Param[];
  body?: string; bodyRequired: boolean; status: number; response?: string; binary?: string;
}
export interface Prop { type: string; ref?: string; items?: string; enum?: string[]; format?: string; description?: string }
export interface Schema { required: string[]; properties: Record<string, Prop> }

export const operations = raw.operations as unknown as Operation[];
export const schemas = raw.schemas as unknown as Record<string, Schema>;
const byKey = new Map(operations.map((o) => [o.key, o]));

/** "GET ~/students" is short for "GET /v1/schools/{school_id}/students". */
export function expand(short: string): string {
  // "GET ~/x" -> "GET /v1/schools/{school_id}/x"; "~/x" -> "/v1/schools/{school_id}/x"
  return short.replace(/(^| )~/, "$1/v1/schools/{school_id}");
}

export function op(short: string): Operation {
  const o = byKey.get(expand(short));
  if (!o) throw new Error(`unknown API operation ${short}`);
  return o;
}

export function hasOp(short: string): boolean {
  return byKey.has(expand(short));
}

/** May this user call the operation at all? (The server narrows further.) */
/** blocked: operation keys the school switched off for the role (role
 * permissions, GET ~/me/role-permissions); the server refuses them too. */
export function allowed(o: Operation, role: Role, permissions: string[], blocked: string[] = []): boolean {
  if (o.public) return true;
  if (!o.roles.includes(role)) return false;
  if (blocked.includes(o.key)) return false;
  if (role === "STAFF" && o.staffPermission) return permissions.includes(o.staffPermission);
  return true;
}
