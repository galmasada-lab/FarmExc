import { describe, expect, it } from "vitest";
import data from "../data/vat/countries.json";
import { SOURCE_TAX, VAT_KINDS, vatKind, vatOnPrice, vatRow, withoutVat } from "./vat";
import { VAT_ROWS } from "./vatData";
import { COUNTRIES } from "./countries";
import { CATALOGUE } from "./catalogue";

describe("VAT table", () => {
  it("matches the research file and uses real country codes", () => {
    const codes = new Set(COUNTRIES.map(([c]) => c));
    expect(Object.keys(VAT_ROWS).length).toBe(data.length);
    for (const x of data) {
      expect(codes.has(x.cc)).toBe(true);
      const row = VAT_ROWS[x.cc]!;
      expect(row.r).toEqual(VAT_KINDS.map((k) => (x.rates as Record<string, number>)[k]));
      for (const r of row.r) expect(r >= 0 && r < 40).toBe(true);
    }
  });
  it("covers every country an official daily or weekly source publishes for", () => {
    for (const cc of ["TW", "MY", "HK", "TR", "GB", "US", "CA", "CL", "ES", "KR", "IN", "DE", "FR", "KE", "NG", "BD"]) expect(vatRow(cc), cc).toBeDefined();
  });
  it("gives every catalogue group a kind except the totals", () => {
    for (const it of CATALOGUE) expect(vatKind(it.group, it.slug) === null, it.slug).toBe(it.group === "totals");
  });
});

describe("vatOnPrice", () => {
  it("takes Chile's IVA out of ODEPA wholesale prices", () => {
    const v = vatOnPrice("cl-odepa", "CL", "wholesale", "produce");
    expect(v).toMatchObject({ known: true, included: true, rate: 19 });
    expect(withoutVat(1190, v)).toBe(1000);
  });
  it("leaves farm-gate and wholesale statistics alone", () => {
    expect(vatOnPrice("faostat-pp", "DE", "producer", "cereals").included).toBe(false);
    expect(vatOnPrice("eu-agrifood-sectors", "HU", "wholesale", "meat").included).toBe(false);
    expect(withoutVat(1000, vatOnPrice("eu-agrifood-sectors", "HU", "wholesale", "meat"))).toBe(1000);
  });
  it("takes the food rate out of a retail price where shelf prices hold it", () => {
    const v = vatOnPrice("some-new-source", "DE", "retail", "produce");
    expect(v).toMatchObject({ included: true, rate: 7 });
    expect(withoutVat(107, v)).toBe(100);
    // US shelf prices exclude sales tax.
    expect(vatOnPrice("some-new-source", "US", "retail", "produce").included).toBe(false);
  });
  it("says so when a country is not in the table", () => {
    expect(vatOnPrice("x", "ZZ", "retail", "produce")).toEqual({ known: false, included: false, rate: 0 });
  });
  it("names every source it knows by a real source id", () => {
    for (const id of Object.keys(SOURCE_TAX)) expect(id).toMatch(/^[a-z0-9-]+$/);
  });
});
