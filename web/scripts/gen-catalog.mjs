// Builds src/api/catalog.gen.json from docs/api/openapi.yaml: one entry per
// API operation, with its roles (x-roles), the STAFF custom-role permission
// (x-staff-permission), parameters, request and response schema names.
// The UI's menus, forms and the coverage test all read this file, so the
// UI can never drift from the backend: regenerate after any API change
// (npm run gen); CI fails if the committed file is stale.
import { readFileSync, writeFileSync } from "node:fs";
import { parse } from "yaml";

const spec = parse(readFileSync(new URL("../../docs/api/openapi.yaml", import.meta.url), "utf8"));
const ref = (s) => (s && s.$ref ? s.$ref.split("/").pop() : undefined);
const schemaName = (s) => {
  if (!s) return undefined;
  if (s.$ref) return ref(s);
  if (s.type === "array" && s.items) return (ref(s.items) || s.items.type || "object") + "[]";
  return s.type;
};
const ops = [];
for (const [path, item] of Object.entries(spec.paths)) {
  for (const method of ["get", "post", "put", "patch", "delete"]) {
    const op = item[method];
    if (!op) continue;
    const params = (op.parameters || []).map((p) => ({
      name: p.name, in: p.in, required: !!p.required, description: p.description || "",
      type: p.schema?.type || "string",
    }));
    const body = op.requestBody?.content?.["application/json"]?.schema;
    const okCode = Object.keys(op.responses || {}).find((c) => c.startsWith("2")) || "200";
    const resp = op.responses?.[okCode]?.content;
    const respSchema = resp?.["application/json"]?.schema;
    const binary = resp && !resp["application/json"] ? Object.keys(resp)[0] : undefined;
    const desc = (op.description || "").replace(/^\*\*Roles:\*\*[^\n]*\n*/, "").trim();
    ops.push({
      key: `${method.toUpperCase()} ${path}`,
      method: method.toUpperCase(), path,
      tag: (op.tags || ["Other"])[0], summary: op.summary || path, description: desc,
      roles: op["x-roles"] || [], staffPermission: op["x-staff-permission"] || null,
      public: !op["x-roles"] && !op.security?.length,
      params, body: schemaName(body), bodyRequired: !!op.requestBody?.required,
      status: Number(okCode), response: schemaName(respSchema), binary,
    });
  }
}
ops.sort((a, b) => a.tag.localeCompare(b.tag) || a.path.localeCompare(b.path) || a.method.localeCompare(b.method));
// Request/response schemas, flattened to what a form or table needs.
const schemas = {};
for (const [name, s] of Object.entries(spec.components?.schemas || {})) {
  schemas[name] = {
    required: s.required || [],
    properties: Object.fromEntries(Object.entries(s.properties || {}).map(([k, v]) => [k, {
      type: v.type || (v.$ref ? "object" : v.allOf ? "object" : "string"),
      ref: ref(v) || ref(v.items) || undefined,
      items: v.items?.type, enum: v.enum || v.items?.enum, format: v.format, description: v.description,
    }])),
  };
}
writeFileSync(new URL("../src/api/catalog.gen.json", import.meta.url), JSON.stringify({ operations: ops, schemas }, null, 1) + "\n");
console.log(`catalog: ${ops.length} operations, ${Object.keys(schemas).length} schemas`);
