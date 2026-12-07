import { readFileSync } from "node:fs";
import { describe, expect, it, vi } from "vitest";
import { ROLES, getWaitlist, joinWaitlist, removeSignup, signupsCsv, topCounts, waitlistProblems, type WaitlistInput } from "./waitlist";

const src = (p: string) => readFileSync(new URL(`../../server/${p}`, import.meta.url), "utf8");
const goRegex = (go: string, name: string) => new RegExp(`${name}\\s*=\\s*regexp\\.MustCompile\\(\`([^\`]+)\`\\)`).exec(go)?.[1];
const good = (): WaitlistInput => ({ email: " Ana.Perez@Example.COM ", name: "Ana  Pérez", country: "ES", role: "farmer", produce: "olives", consent: true, website: "" });

describe("rules shared with the server (read from the Go source)", () => {
  const go = src("internal/waitlist/waitlist.go");
  const ts = readFileSync(new URL("./waitlist.ts", import.meta.url), "utf8");
  const tsRegex = (name: string) => new RegExp(`const ${name} =\\s*/(.+)/u?;`).exec(ts)?.[1];
  it("email, name and produce rules are the server's", () => {
    for (const [goName, tsName] of [["emailRe", "EMAIL_RE"], ["nameRe", "NAME_RE"], ["produceRe", "PRODUCE_RE"]]) {
      expect(tsRegex(tsName!), tsName).toBe(goRegex(go, goName!));
    }
  });
  it("roles are the server's, in order, and the database check's", () => {
    const m = /var Roles = \[\]string\{([^}]+)\}/.exec(go)?.[1];
    expect(m?.split(",").map((s) => s.trim().replace(/"/g, ""))).toEqual(ROLES.map((r) => r.value));
    const schema = src("internal/ledger/schema.sql");
    const check = /role\s+text\s+NOT NULL CHECK \(role IN \(([^)]+)\)\)/.exec(schema)?.[1];
    expect(check?.split(",").map((s) => s.trim().replace(/'/g, ""))).toEqual(ROLES.map((r) => r.value));
  });
});

describe("waitlistProblems", () => {
  it("accepts a good sign-up, trimming and lower-casing", () => {
    expect(waitlistProblems(good())).toEqual({});
  });
  it.each([
    ["email", { email: "ana.example.com" }],
    ["email", { email: "ana@example" }],
    ["email", { email: "ana..p@example.com" }],
    ["email", { email: "ana@example.com\nBcc: x@y.z" }],
    ["email", { email: `${"a".repeat(250)}@ex.com` }],
    ["name", { name: "A" }],
    ["name", { name: "<script>" }],
    ["country", { country: "XX" }],
    ["country", { country: "" }],
    ["role", { role: "" }],
    ["produce", { produce: "a".repeat(121) }],
    ["produce", { produce: "<b>" }],
    ["consent", { consent: false }],
  ] as const)("flags %s for %j", (field, change) => {
    const p = waitlistProblems({ ...good(), ...change } as WaitlistInput);
    expect(Object.keys(p)).toEqual([field]);
  });
});

describe("API calls", () => {
  const ok = (data: unknown, status = 200) => vi.fn(async () => new Response(JSON.stringify({ mode: "simulation", data }), { status }));
  it("joinWaitlist sends the tidied form, including the hidden field", async () => {
    const f = ok({ status: "on the list" }, 202);
    await joinWaitlist(good(), f);
    const [path, init] = f.mock.calls[0] as unknown as [string, RequestInit];
    expect(path).toBe("/api/v1/waitlist");
    expect(init.method).toBe("POST");
    expect(JSON.parse(init.body as string)).toEqual({ ...good(), email: "ana.perez@example.com", name: "Ana Pérez" });
  });
  it("operator list and removal carry the token", async () => {
    const f = ok({ total: 0, byCountry: {}, byRole: {}, signups: [] });
    await getWaitlist("T", f);
    const g = ok({ deleted: 7 });
    await removeSignup("T", 7, g);
    expect((f.mock.calls[0] as unknown as [string, RequestInit])[1].headers).toMatchObject({ Authorization: "Bearer T" });
    const [path, init] = g.mock.calls[0] as unknown as [string, RequestInit];
    expect(path).toBe("/api/v1/admin/waitlist/7");
    expect(init.method).toBe("DELETE");
  });
});

describe("operator helpers", () => {
  it("topCounts sorts by count then key", () => {
    expect(topCounts({ KE: 2, ES: 5, BR: 2, IL: 1 }, 3)).toEqual([["ES", 5], ["BR", 2], ["KE", 2]]);
  });
  it("signupsCsv quotes, escapes and defuses spreadsheet formulas", () => {
    const csv = signupsCsv([
      { id: 1, email: "a@b.co", name: "O'Brien, Pat", country: "IE", role: "farmer", produce: 'say "hi"', createdMs: Date.UTC(2026, 11, 7) },
      { id: 2, email: "c@d.co", name: "=HYPERLINK(1)", country: "IL", role: "buyer", produce: "-1+2", createdMs: Date.UTC(2026, 11, 8) },
    ]);
    expect(csv.split("\r\n")).toEqual([
      "email,name,country,role,produce,joined_utc",
      'a@b.co,"O\'Brien, Pat",IE,farmer,"say ""hi""",2026-12-07T00:00:00.000Z',
      "c@d.co,'=HYPERLINK(1),IL,buyer,'-1+2,2026-12-08T00:00:00.000Z",
      "",
    ]);
  });
});
