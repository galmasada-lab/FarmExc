import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { CATALOGUE, bySlug, grouped, ref } from "./catalogue";
import { COUNTRIES } from "./countries";
import { ITEM_COMMODITY, ITEM_EXCHANGE, ITEM_RESCUE, compact, pct, permille, sharePermille, volume } from "./fao";
import { PRODUCTS } from "./products";
import { GROUP_ORDER, PWORDS } from "./productsI18n";
import { matches } from "@/components/products/ProductIndex";

const psv = readFileSync(new URL("../data/products/items.psv", import.meta.url), "utf8")
  .split("\n")
  .filter((l) => l.trim() && !l.startsWith("#"))
  .map((l) => l.split("|"));

describe("product catalogue", () => {
  it("is built from items.psv (run scripts/catalogue.py after editing it)", () => {
    expect(CATALOGUE.length).toBe(psv.length);
    for (const [code, slug, group, ...names] of psv) {
      const it = bySlug(slug!);
      expect(it, slug).toBeDefined();
      expect(it!.code).toBe(Number(code));
      expect(it!.group).toBe(group);
      expect(Object.values(it!.names)).toEqual(names);
    }
  });

  it("has unique, URL-safe slugs and codes in known groups", () => {
    expect(new Set(CATALOGUE.map((i) => i.slug)).size).toBe(CATALOGUE.length);
    expect(new Set(CATALOGUE.map((i) => i.code)).size).toBe(CATALOGUE.length);
    for (const i of CATALOGUE) {
      expect(i.slug).toMatch(/^[a-z0-9]+(-[a-z0-9]+)*$/);
      expect(GROUP_ORDER).toContain(i.group);
      expect(i.fao.length).toBeGreaterThan(2);
      for (const n of Object.values(i.names)) expect(n.trim().length, `${i.slug} name`).toBeGreaterThan(1);
    }
    expect(grouped().reduce((n, g) => n + g.items.length, 0)).toBe(CATALOGUE.length);
  });

  it("links only to real countries", () => {
    const iso = new Set(COUNTRIES.map(([c]) => c));
    let pairs = 0;
    for (const i of CATALOGUE) {
      expect(i.countries.length, i.slug).toBeGreaterThan(0);
      expect(new Set(i.countries).size).toBe(i.countries.length);
      for (const c of i.countries) expect(iso.has(c), `${i.slug} ${c}`).toBe(true);
      pairs += i.countries.length;
    }
    expect(pairs).toBeLessThan(49_000); // one sitemap holds at most 50,000 URLs
    expect(bySlug("wheat")!.countries.slice(0, 2)).toEqual(["CN", "IN"]);
    expect(bySlug("cattle")!.animals).toBe(true);
    expect(bySlug("wheat")!.animals).toBe(false);
    expect("countries" in ref(bySlug("wheat")!)).toBe(false);
  });

  it("maps products to markets, rescue and the exchange", () => {
    const codes = new Set(CATALOGUE.map((i) => i.code));
    for (const c of [...Object.keys(ITEM_COMMODITY), ...Object.keys(ITEM_RESCUE), ...Object.keys(ITEM_EXCHANGE)]) expect(codes.has(Number(c)), c).toBe(true);
    const ex = new Set(PRODUCTS.map((p) => p.code));
    for (const list of Object.values(ITEM_EXCHANGE)) for (const p of list) expect(ex.has(p), p).toBe(true);
  });

  it("finds products in every language", () => {
    expect(matches(ref(bySlug("potatoes")!), "תפוחי")).toBe(true);
    expect(matches(ref(bySlug("wheat")!), "ble")).toBe(true); // Blé without the accent
    expect(matches(ref(bySlug("wheat")!), "ngano")).toBe(true);
    expect(matches(ref(bySlug("wheat")!), "maize")).toBe(false);
  });
});

describe("product page words", () => {
  it("has every word in every language", () => {
    const keys = Object.keys(PWORDS.en).sort();
    for (const [lang, w] of Object.entries(PWORDS)) {
      expect(Object.keys(w).sort(), lang).toEqual(keys);
      for (const g of GROUP_ORDER) expect(w.pGroup[g], `${lang} ${g}`).toBeTruthy();
      for (const [k, v] of Object.entries(w)) if (typeof v === "string") expect(v.trim(), `${lang}.${k}`).not.toBe("");
    }
  });
});

describe("FAO figures", () => {
  it("formats without inventing precision", () => {
    expect(pct(permille(110, 100), true)).toBe("+10.0%");
    expect(pct(permille(95, 100), true)).toBe("−5.0%");
    expect(pct(permille(5, undefined))).toBe("–");
    expect(pct(sharePermille(14010000000, 79848171107))).toBe("17.5%");
    expect(compact(79848171107, "en")).toBe("798.5M");
    expect(volume({ year: 2024, production: 5, stocks: 7 }, true)).toBe(7);
    expect(volume({ year: 2024, production: 5 }, false)).toBe(5);
  });
});
