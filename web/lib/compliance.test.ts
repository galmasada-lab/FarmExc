import { readFileSync } from "node:fs";
import { describe, expect, it, vi } from "vitest";
import {
  ACCOUNT_TYPES,
  ALERT_KINDS,
  DETAIL_LABELS,
  NAME_RE,
  NOTE_RE,
  countryName,
  decideKyc,
  formatMs,
  getAlerts,
  getKycQueue,
  getProfile,
  nameProblem,
  noteProblem,
  ownerKey,
  profileProblems,
  reviewAlert,
  sharedOwners,
  submitProfile,
} from "./compliance";
import { COUNTRIES } from "./countries";

const src = (p: string) => readFileSync(new URL(`../../server/${p}`, import.meta.url), "utf8");
const goRegex = (go: string, name: string) => new RegExp(`${name}\\s*=\\s*regexp\\.MustCompile\\(\`([^\`]+)\`\\)`).exec(go)?.[1];

describe("rules shared with the server (read from the Go source)", () => {
  const kyc = src("internal/kyc/kyc.go");
  it("name and note rules are the server's", () => {
    expect(goRegex(kyc, "nameRe")).toBe(NAME_RE.source);
    expect(goRegex(kyc, "noteRe")).toBe(NOTE_RE.source);
    expect(goRegex(src("internal/surveillance/store.go"), "noteRe")).toBe(NOTE_RE.source);
  });
  it("participant types are the server's, in order", () => {
    const m = /var Types = \[\]string\{([^}]+)\}/.exec(kyc)?.[1];
    expect(m?.split(",").map((s) => s.trim().replace(/"/g, ""))).toEqual(ACCOUNT_TYPES.map((t) => t.value));
  });
  it("country codes are the server's ISO 3166 list", () => {
    const go = src("internal/kyc/countries.go");
    const codes = [...go.matchAll(/"([A-Z]{2})"/g)].map((m) => m[1]).sort();
    expect(codes.length).toBe(249);
    expect(COUNTRIES.map(([c]) => c).sort()).toEqual(codes);
    expect(countryName("IL")).toBe("Israel");
    expect(countryName("KE")).toBe("Kenya");
    expect(countryName("ZZ")).toBe("ZZ");
  });
  it("alert kinds match the database check and every detail key the detector writes has a label", () => {
    const schema = src("internal/ledger/schema.sql");
    const table = schema.slice(schema.indexOf("CREATE TABLE IF NOT EXISTS surveillance_alerts"));
    const kinds = /CHECK \(kind IN \(([^)]+)\)\)/.exec(table)?.[1];
    expect(kinds?.split(",").map((s) => s.trim().replace(/'/g, ""))).toEqual(Object.keys(ALERT_KINDS));
    const det = src("internal/surveillance/detect.go");
    const keys = new Set([...det.matchAll(/"([a-zA-Z]+)":\s/g)].map((m) => m[1]!));
    expect(keys.size).toBeGreaterThan(8);
    for (const k of keys) expect(DETAIL_LABELS[k], k).toBeTruthy();
  });
});

describe("profile validation", () => {
  it("accepts names in any script and collapses spaces like the server", () => {
    expect(nameProblem("Legal name", "  Dana   Levi ", true)).toBeNull();
    expect(nameProblem("Legal name", "דנה לוי", true)).toBeNull();
    expect(nameProblem("Organisation", "Agro & Co. (S.A.)", false)).toBeNull();
    expect(nameProblem("Organisation", "", false)).toBeNull();
    expect(nameProblem("Legal name", " ", true)).toBe("Legal name is required.");
    expect(nameProblem("Legal name", "D", true)).toMatch(/at least 2/);
    expect(nameProblem("Legal name", "x".repeat(81), true)).toMatch(/80 characters/);
    expect(nameProblem("Legal name", "<script>", true)).toMatch(/letters, digits/);
    expect(nameProblem("Legal name", "a\nb", true)).toMatch(/one line/);
    expect(ownerKey("  ACME   Farms Ltd ")).toBe("acme farms ltd");
  });
  it("reports each problem by field", () => {
    expect(profileProblems({ accountType: "farmer", legalName: "Dana Levi", country: "IL", organisation: "", beneficialOwner: "" })).toEqual({});
    expect(Object.keys(profileProblems({ accountType: "pirate", legalName: "", country: "XX", organisation: "<", beneficialOwner: "<" })).sort()).toEqual([
      "accountType",
      "beneficialOwner",
      "country",
      "legalName",
      "organisation",
    ]);
  });
  it("notes: required for rejections and reviews, 3-120 characters", () => {
    expect(noteProblem("", false)).toBeNull();
    expect(noteProblem("", true)).toMatch(/short note/);
    expect(noteProblem("ok", true)).toMatch(/at least 3/);
    expect(noteProblem("é".repeat(120), true)).toBeNull();
    expect(noteProblem("x".repeat(121), true)).toMatch(/120/);
    expect(noteProblem("<b>no</b>", true)).toMatch(/basic punctuation/);
  });
});

describe("helpers", () => {
  it("finds accounts that share a beneficial owner", () => {
    const m = sharedOwners([
      { account: "alice", beneficialOwner: "Cohen Holdings" },
      { account: "bob", beneficialOwner: "cohen  holdings" },
      { account: "carol", beneficialOwner: "Mizrahi" },
      { account: "dan", beneficialOwner: "COHEN HOLDINGS" },
    ]);
    expect(m.get("alice")).toEqual(["bob", "dan"]);
    expect(m.get("dan")).toEqual(["alice", "bob"]);
    expect(m.get("carol")).toEqual([]);
  });
  it("formats alert durations", () => {
    expect(formatMs(850)).toBe("850 ms");
    expect(formatMs(4_260)).toBe("4.2 s");
    expect(formatMs(180_000)).toBe("3 min");
  });
});

describe("API calls", () => {
  it("hit the profile, identity review and alert endpoints", async () => {
    const f = vi.fn(async (_u: string, _i?: RequestInit) => new Response(JSON.stringify({ mode: "simulation", data: { account: "a", status: "submitted" } })));
    const F = f as unknown as typeof fetch;
    await getProfile("t", F);
    await submitProfile("t", { accountType: "farmer", legalName: " Dana  Levi ", country: "IL", organisation: "", beneficialOwner: "" }, F);
    await getKycQueue("op", "submitted", F);
    await getKycQueue("op", "", F);
    await decideKyc("op", "alice", "reject", " Wrong country ", F);
    await getAlerts("op", "open", F);
    await reviewAlert("op", 7, "escalated", "Referred", F);
    expect(f.mock.calls.map(([u, i]) => `${i?.method ?? "GET"} ${u}`)).toEqual([
      "GET /api/v1/profile",
      "PUT /api/v1/profile",
      "GET /api/v1/admin/kyc?status=submitted",
      "GET /api/v1/admin/kyc",
      "POST /api/v1/admin/kyc/alice/decide",
      "GET /api/v1/admin/alerts?status=open",
      "POST /api/v1/admin/alerts/7/review",
    ]);
    expect(f.mock.calls[1]![1]?.body).toBe('{"accountType":"farmer","legalName":"Dana Levi","country":"IL","organisation":"","beneficialOwner":""}');
    expect(f.mock.calls[4]![1]?.body).toBe('{"decision":"reject","note":"Wrong country"}');
    expect(f.mock.calls[6]![1]?.body).toBe('{"outcome":"escalated","note":"Referred"}');
    expect((f.mock.calls[2]![1]?.headers as Record<string, string>).Authorization).toBe("Bearer op");
  });
  it("refuses replies not marked simulated", async () => {
    const f = vi.fn(async () => new Response(JSON.stringify({ data: [] }))) as unknown as typeof fetch;
    await expect(getAlerts("op", "", f)).rejects.toThrow(/simulated/);
  });
});
