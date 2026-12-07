import { readFileSync } from "node:fs";
import { describe, expect, it, vi } from "vitest";
import {
  QUEUES,
  canRelease,
  clearOperator,
  getAllEscrows,
  haltInstrument,
  haltReasonProblem,
  inspectEscrow,
  issueReceipt,
  loadOperator,
  parseOperatorToken,
  resolveEscrow,
  resumeInstrument,
  saveOperator,
  sha256Hex,
  textProblem,
} from "./admin";

const NOW = Date.UTC(2026, 11, 7, 6, 0, 0);
const b64 = (o: unknown) => Buffer.from(JSON.stringify(o)).toString("base64url");
const tok = (claims: Record<string, unknown>) => `${b64({ alg: "HS256", typ: "JWT" })}.${b64(claims)}.c2ln`;
const good = tok({ sub: "gal-ops", role: "admin", exp: NOW / 1000 + 3600, mode: "simulation" });

function memStore() {
  const m = new Map<string, string>();
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), removeItem: (k: string) => void m.delete(k) };
}

describe("parseOperatorToken", () => {
  it("reads a valid operator token, trimming whitespace", () => {
    expect(parseOperatorToken(`  ${good}\n`, NOW)).toEqual({ token: good, name: "gal-ops", expiresMs: NOW + 3_600_000 });
  });
  it("explains every kind of bad token", () => {
    const cases: [string, RegExp][] = [
      ["", /not an operator token/],
      ["a.b", /not an operator token/],
      ["a.b.c d", /not an operator token/],
      ["aaa.!!!.ccc", /not an operator token/],
      ["aaa.bm90IGpzb24.ccc", /cannot be read/],
      [tok({ sub: "x", role: "trader", exp: NOW / 1000 + 60, mode: "simulation" }), /trader token/],
      [tok({ sub: "x", role: "admin", exp: NOW / 1000 + 60, mode: "live" }), /simulation-mode/],
      [tok({ sub: "x", role: "admin", exp: NOW / 1000, mode: "simulation" }), /expired/],
      [tok({ sub: 5, role: "admin", exp: NOW / 1000 + 60, mode: "simulation" }), /cannot be read/],
      [tok({ sub: "x", role: "admin", exp: 1.5, mode: "simulation" }), /cannot be read/],
    ];
    for (const [t, re] of cases) {
      const r = parseOperatorToken(t, NOW);
      expect("problem" in r && r.problem, t).toMatch(re);
    }
  });
  it("reads unicode claims", () => {
    const r = parseOperatorToken(tok({ sub: "ops", role: "admin", exp: NOW / 1000 + 60, mode: "simulation", note: "Ünïcode" }), NOW);
    expect("name" in r && r.name).toBe("ops");
  });
});

describe("operator storage", () => {
  it("saves, loads only unexpired tokens, and clears", () => {
    const s = memStore();
    expect(loadOperator(NOW, s)).toBeNull();
    saveOperator(good, s);
    expect(loadOperator(NOW, s)?.name).toBe("gal-ops");
    expect(loadOperator(NOW + 3_600_000, s)).toBeNull();
    clearOperator(s);
    expect(loadOperator(NOW, s)).toBeNull();
  });
  it("survives storage that throws", () => {
    const bad = { getItem: () => { throw new Error("blocked"); }, setItem: () => { throw new Error("blocked"); }, removeItem: () => { throw new Error("blocked"); } };
    expect(() => saveOperator(good, bad)).not.toThrow();
    expect(loadOperator(NOW, bad)).toBeNull();
    expect(() => clearOperator(bad)).not.toThrow();
    expect(loadOperator(NOW, null)).toBeNull();
  });
});

describe("rules shared with the server", () => {
  it("free-text rule is the server's, read from the Go source", () => {
    const go = readFileSync(new URL("../../server/internal/delivery/delivery.go", import.meta.url), "utf8");
    expect(/textRe\s*=\s*regexp\.MustCompile\(`([^`]+)`\)/.exec(go)?.[1]).toBe("^[\\p{L}\\p{N} .,:;()/'&+_-]{1,80}$");
    expect(textProblem("Grade", "No. 2 (12.5% protein)")).toMatch(/basic punctuation/);
    expect(textProblem("Grade", "No. 2 (12.5 protein)")).toBeNull();
    expect(textProblem("Notes", "", false)).toBeNull();
    expect(textProblem("Grade", " ")).toBe("Grade is required.");
    expect(textProblem("Grade", "é".repeat(81))).toMatch(/80 characters/);
  });
  it("halt reasons: 3-120 characters on one line, counted like the server (runes)", () => {
    const go = readFileSync(new URL("../../server/internal/api/admin.go", import.meta.url), "utf8");
    expect(go).toContain("n < 3 || n > 120");
    expect(haltReasonProblem("ab")).toMatch(/at least 3/);
    expect(haltReasonProblem("Port strike")).toBeNull();
    expect(haltReasonProblem("é".repeat(120))).toBeNull();
    expect(haltReasonProblem("x".repeat(121))).toMatch(/120/);
    expect(haltReasonProblem("a\nb c")).toMatch(/one line/);
    expect(haltReasonProblem("<b>x</b>")).toMatch(/plain text/);
  });
  it("release only for disputed deliveries that were shipped", () => {
    expect(canRelease({ state: "disputed", receiptId: 4 })).toBe(true);
    expect(canRelease({ state: "disputed" })).toBe(false);
    expect(canRelease({ state: "inspected", receiptId: 4 })).toBe(false);
    expect(QUEUES[0].state).toBe("disputed");
  });
  it("fingerprints a file with SHA-256", async () => {
    expect(await sha256Hex(new TextEncoder().encode("abc").buffer as ArrayBuffer)).toBe("ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");
  });
});

describe("admin API calls", () => {
  it("hit the operator endpoints with the token", async () => {
    const f = vi.fn(async (_u: string, _i?: RequestInit) => new Response(JSON.stringify({ mode: "simulation", data: { symbol: "X", status: "halted", id: 1 } })));
    const F = f as unknown as typeof fetch;
    await haltInstrument("t", "FX-WHT-Z26", "Port strike", F);
    await resumeInstrument("t", "FX-WHT-Z26", F);
    await getAllEscrows("t", "disputed", F);
    await getAllEscrows("t", "", F);
    await inspectEscrow("t", "s0:t1", { passed: true, grade: "No. 2", notes: "", reportSha256: "0".repeat(64) }, F);
    await resolveEscrow("t", "s0:t1", "refund", "late", F);
    await issueReceipt("t", { product: "WHT", grade: "g", units: 50, location: "l", warehouse: "w", owner: "o" }, F);
    expect(f.mock.calls.map(([u, i]) => `${i?.method ?? "GET"} ${u}`)).toEqual([
      "POST /api/v1/admin/instruments/FX-WHT-Z26/halt",
      "POST /api/v1/admin/instruments/FX-WHT-Z26/resume",
      "GET /api/v1/admin/escrows?state=disputed",
      "GET /api/v1/admin/escrows",
      "POST /api/v1/admin/escrows/s0%3At1/inspect",
      "POST /api/v1/admin/escrows/s0%3At1/resolve",
      "POST /api/v1/admin/receipts",
    ]);
    expect(f.mock.calls[0]![1]?.body).toBe('{"reason":"Port strike"}');
    expect(f.mock.calls[5]![1]?.body).toBe('{"outcome":"refund","note":"late"}');
    expect((f.mock.calls[0]![1]?.headers as Record<string, string>).Authorization).toBe("Bearer t");
  });
});
