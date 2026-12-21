import { readdirSync, readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { ENDPOINTS, openApi } from "./openapi";

const dir = new URL("../../server/internal/api/", import.meta.url);
const routes = new Set<string>();
for (const f of readdirSync(dir)) {
  if (!f.endsWith(".go") || f.endsWith("_test.go")) continue;
  for (const m of readFileSync(new URL(f, dir), "utf8").matchAll(/HandleFunc\("(GET|POST) (\/api\/v1\/[^"]+)"/g)) routes.add(`${m[1]} ${m[2]}`);
}

describe("buyer API description", () => {
  it("every documented endpoint is a real server route", () => {
    expect(routes.size).toBeGreaterThan(50);
    for (const e of ENDPOINTS) expect(routes, `${e.method} ${e.path}`).toContain(`${e.method} ${e.path}`);
  });
  it("is a valid-looking OpenAPI 3.1 document with keys on non-public endpoints", () => {
    const doc = openApi() as { openapi: string; paths: Record<string, Record<string, { security?: unknown; parameters?: { name: string; in: string }[] }>> };
    expect(doc.openapi).toBe("3.1.0");
    for (const e of ENDPOINTS) {
      const op = doc.paths[e.path]![e.method.toLowerCase()]!;
      expect(!!op.security).toBe(e.access !== "public");
      for (const name of e.path.match(/\{(\w+)\}/g) ?? []) expect(op.parameters?.some((p) => p.in === "path" && `{${p.name}}` === name)).toBe(true);
    }
  });
});
