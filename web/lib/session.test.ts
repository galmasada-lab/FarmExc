import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { SESSION_KEY, accountNameProblem, clearSession, loadSession, passwordProblem, saveSession } from "./session";

function memStore() {
  const m = new Map<string, string>();
  return {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
    removeItem: (k: string) => void m.delete(k),
    raw: m,
  };
}

const throwing = {
  getItem: () => {
    throw new Error("blocked");
  },
  setItem: () => {
    throw new Error("blocked");
  },
  removeItem: () => {
    throw new Error("blocked");
  },
};

describe("accountNameProblem", () => {
  it.each(["abc", "green-valley-farm", "farm_01", "0ab", "a".repeat(32)])("accepts %s", (n) =>
    expect(accountNameProblem(n)).toBeNull(),
  );
  it.each(["", "ab", "a".repeat(33), "Abc", "-abc", "_abc", "ab c", "abc!", "mm-sim-bot", "fårm"])("rejects %j", (n) =>
    expect(accountNameProblem(n)).toEqual(expect.any(String)),
  );

  it("uses the same pattern as the server", () => {
    const go = readFileSync(new URL("../../server/internal/auth/auth.go", import.meta.url), "utf8");
    const m = /accountRE\s*=\s*regexp\.MustCompile\(`([^`]+)`\)/.exec(go);
    expect(m?.[1]).toBe("^[a-z0-9][a-z0-9_-]{2,31}$");
    expect(/MMPrefix\s*=\s*"mm-sim-"/.test(go)).toBe(true);
  });

  it("agrees with the server pattern on random names", () => {
    const server = /^[a-z0-9][a-z0-9_-]{2,31}$/;
    const chars = "abz09_-A .!";
    let seed = 7;
    const rnd = (n: number) => ((seed = (seed * 1103515245 + 12345) % 2 ** 31), seed % n);
    for (let i = 0; i < 5000; i++) {
      let s = "";
      const len = rnd(36);
      for (let j = 0; j < len; j++) s += chars[rnd(chars.length)];
      expect(accountNameProblem(s) === null).toBe(server.test(s) && !s.startsWith("mm-sim-"));
    }
  });
});

describe("stored session", () => {
  const s = {
    token: "t",
    account: "green-farm",
    role: "trader",
    expires: "2026-12-04T18:00:00Z",
  };

  it("round-trips until it expires", () => {
    const st = memStore();
    saveSession(s, st);
    expect(loadSession(new Date("2026-12-04T17:59:59Z"), st)).toEqual(s);
    expect(loadSession(new Date("2026-12-04T18:00:00Z"), st)).toBeNull();
  });

  it("ignores malformed values", () => {
    const st = memStore();
    for (const v of ["{", "null", "42", '{"token":1}', '{"token":"t","account":"a","expires":"never"}']) {
      st.raw.set(SESSION_KEY, v);
      expect(loadSession(new Date(0), st)).toBeNull();
    }
  });

  it("clears", () => {
    const st = memStore();
    saveSession(s, st);
    clearSession(st);
    expect(st.raw.size).toBe(0);
  });

  it("works without storage or with blocked storage", () => {
    expect(() => saveSession(s, null)).not.toThrow();
    expect(loadSession(new Date(0), null)).toBeNull();
    expect(() => saveSession(s, throwing)).not.toThrow();
    expect(loadSession(new Date(0), throwing)).toBeNull();
    expect(() => clearSession(throwing)).not.toThrow();
  });
});

describe("passwordProblem", () => {
  // The same table as server/internal/credentials TestPolicy, so the form and the server agree.
  const table: [string, boolean][] = [
    ["short", false],
    ["exactly10!", true],
    ["ten-émoji-ok", true],
    ["my-farm-name-pw", false],
    ["My-FARM-NAME-again", false],
    ["a".repeat(257), false],
    ["Green Valley 2026 spring", true],
  ];
  it.each(table)("%s → acceptable %s", (pw, ok) => expect(passwordProblem("farm-name", pw) === null).toBe(ok));
});
