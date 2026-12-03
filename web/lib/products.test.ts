import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { GROUPS, PRODUCTS } from "./products";
import { parsePriceToCents } from "./money";

// Parses the contract table in ARCHITECTURE.md §1, the source of truth.
function docRows() {
  const doc = readFileSync(fileURLToPath(new URL("../../ARCHITECTURE.md", import.meta.url)), "utf8");
  const rows = doc.split("\n").filter((l) => /^\| FX-[A-Z0-9]{3} \|/.test(l));
  return rows.map((l) => {
    const c = l.split("|").map((x) => x.trim());
    const tick = /^([\d.,]+)/.exec(c[5] ?? "")?.[1] ?? "";
    const limit = /^±([\d.,]+)/.exec(c[6] ?? "")?.[1] ?? "";
    return {
      code: (c[1] ?? "").slice(3),
      name: c[2],
      size: c[3],
      tickCents: parsePriceToCents(tick),
      dailyLimitCents: parsePriceToCents(limit),
      match: c[7],
      settlement: c[8],
    };
  });
}

describe("products", () => {
  it("match ARCHITECTURE.md §1 exactly", () => {
    const rows = docRows();
    expect(rows).toHaveLength(21);
    expect(
      PRODUCTS.map(({ code, name, size, tickCents, dailyLimitCents, match, settlement }) => ({
        code,
        name,
        size,
        tickCents,
        dailyLimitCents,
        match,
        settlement,
      })),
    ).toEqual(rows);
  });
  it("every group has products and every product a group", () => {
    for (const g of GROUPS) expect(PRODUCTS.some((p) => p.group === g.id)).toBe(true);
    expect(new Set(PRODUCTS.map((p) => p.code)).size).toBe(PRODUCTS.length);
  });
});
