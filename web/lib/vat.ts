import { VAT_ROWS } from "./vatData";

// VAT (GST, IVA, sales tax...) on farm products, per country and trade level, so research can put
// prices from different countries on one basis: without VAT. The table (lib/vatData.ts, built from
// data/vat/countries.json by scripts/vat-data.py) gives the rate a sale of each kind of product
// carries; SOURCE_TAX says whether each publisher's price already holds that tax. Removing it is an
// estimate: rates change, some products inside a kind differ, and the confidence of each country's
// research is kept alongside. Deals on Buy & sell are never touched by this.

/** Kinds of product the table gives a rate for, in the order of VatRow.r. */
export const VAT_KINDS = ["produce", "cereals", "meat", "dairy", "eggs", "live", "otherFood", "nonFood"] as const;
export type VatKind = (typeof VAT_KINDS)[number];

export interface VatRow {
  /** Local name of the tax. */
  t: string;
  /** Standard rate in percent; null where there is no such tax. */
  s: number | null;
  /** Rate in percent on a sale of each kind, in VAT_KINDS order. 0 = zero-rated, exempt or no tax. */
  r: number[];
  /** Shelf prices include the tax by law (false in the US and Canada, where it is added at the till). */
  i: boolean;
  /** A farmer's own sale: taxed | exempt | zero | flat (flat-rate scheme) | threshold | none. */
  f: string;
  /** Confidence of the research: h(igh), m(edium), l(ow). */
  c: "h" | "m" | "l";
  /** Day the rules were checked. */
  d: string;
}

export const vatRow = (country: string): VatRow | undefined => VAT_ROWS[country.toUpperCase()];

/** The kind of product a catalogue group (and FAO item slug) falls in; null for totals. */
export function vatKind(group: string | undefined, slug?: string): VatKind | null {
  if (slug && /(wool|hides|skins|silk|beeswax|beer|wine)/.test(slug)) return "nonFood";
  switch (group) {
    case "fruits":
    case "vegetables":
    case "roots":
    case "pulses":
    case "nuts":
      return "produce";
    case "cereals":
      return "cereals";
    case "meat":
      return "meat";
    case "dairy":
      return "dairy";
    case "eggs":
      return "eggs";
    case "animals":
      return "live";
    case "oilseeds":
    case "stimulants":
    case "processed":
    case "sugar":
    case "animal-other":
      return "otherFood";
    case "fibres":
      return "nonFood";
  }
  return null;
}

/**
 * Whether each publisher's price holds the tax. "excluded": quoted net (farm-gate and wholesale
 * statistics, B2B); "included": what the buyer paid, tax and all. Where a source has no entry, a
 * retail price holds the tax when the country's shelf prices do, and other levels are net.
 */
export const SOURCE_TAX: Record<string, { tax: "excluded" | "included"; why: string }> = {
  "faostat-pp": { tax: "excluded", why: "FAO producer prices are farm-gate prices without taxes" },
  "faostat-pa": { tax: "excluded", why: "FAO producer prices are farm-gate prices without taxes" },
  "eu-agrifood": { tax: "excluded", why: "EU market price notifications (Reg. 2017/1185) are net of VAT" },
  "eu-agrifood-sectors": { tax: "excluded", why: "EU market price notifications (Reg. 2017/1185) are net of VAT" },
  "uk-defra": { tax: "excluded", why: "wholesale; fresh food is zero-rated in the UK" },
  "usda-mmn": { tax: "excluded", why: "no VAT in the US; cash and terminal-market prices" },
  "usda-nass-prices": { tax: "excluded", why: "prices received by farmers; no VAT in the US" },
  "ca-statcan": { tax: "excluded", why: "farm product prices; basic groceries are zero-rated in Canada" },
  "cl-odepa": { tax: "included", why: "ODEPA wholesale bulletins say \"Precios con IVA\" (19%)" },
  "es-mercamadrid": { tax: "excluded", why: "wholesale market reference prices, assumed net of IVA (not stated)" },
  "tw-moa": { tax: "excluded", why: "unprocessed farm products are exempt from business tax in Taiwan" },
  "hk-afcd": { tax: "excluded", why: "no VAT in Hong Kong" },
  "tr-izmir": { tax: "excluded", why: "wholesale market (hal) prices, assumed net of KDV (not stated)" },
  "agmarknet": { tax: "excluded", why: "mandi prices; fresh produce is nil-rated under GST" },
  "my-pricecatcher": { tax: "included", why: "retail shelf prices; fresh food is exempt from sales tax" },
  wfp: { tax: "included", why: "prices paid in local markets; most staples are exempt and most traders below the threshold" },
};

export interface VatOnPrice {
  /** The table has the country. */
  known: boolean;
  /** The published price holds the tax. */
  included: boolean;
  /** Rate in percent for this kind of product in this country (0 when none applies or unknown). */
  rate: number;
  /** Research confidence for the country. */
  confidence?: VatRow["c"];
}

/** What VAT a published price carries. */
export function vatOnPrice(source: string, country: string, level: string | undefined, kind: VatKind | null): VatOnPrice {
  const row = vatRow(country);
  if (!row || !kind) return { known: false, included: false, rate: 0 };
  const rate = row.r[VAT_KINDS.indexOf(kind)] ?? 0;
  const s = SOURCE_TAX[source];
  const included = s ? s.tax === "included" : level === "retail" && row.i;
  return { known: true, included, rate, confidence: row.c };
}

/** A price without the tax it holds, in the same minor units. */
export function withoutVat(minor: number, v: VatOnPrice): number {
  return v.included && v.rate > 0 ? Math.round((minor * 100) / (100 + v.rate)) : minor;
}
