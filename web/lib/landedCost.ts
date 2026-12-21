// Landed cost: what a delivered tonne really costs the buyer, in the buyer's currency. It adds to
// the seller's price whatever the Incoterm leaves to the buyer (export charges, sea freight,
// insurance), the import duty and tax at destination, port and clearance charges, delivery to
// the buyer's door and FarmExc's buyer fee. Money stays an integer count of minor units (D3);
// every multiplication by a rate goes through BigInt with half-away-from-zero rounding.

import { convertMinor, divRound, type FxRates } from "./fx";

export const INCOTERMS = ["EXW", "FCA", "FAS", "FOB", "CFR", "CPT", "CIF", "CIP", "DAP", "DPU", "DDP"] as const;
export type Incoterm = (typeof INCOTERMS)[number];

export const INCOTERM_NAMES: Record<Incoterm, string> = {
  EXW: "Ex works (buyer collects at the farm or warehouse)",
  FCA: "Free carrier (seller hands over to the buyer's carrier)",
  FAS: "Free alongside ship",
  FOB: "Free on board (seller loads the ship)",
  CFR: "Cost and freight (seller pays the sea freight)",
  CPT: "Carriage paid to",
  CIF: "Cost, insurance and freight",
  CIP: "Carriage and insurance paid to",
  DAP: "Delivered at place (buyer clears customs)",
  DPU: "Delivered at place unloaded",
  DDP: "Delivered duty paid (seller pays everything)",
};

/** Which costs the buyer still pays on top of the price, by Incoterm (Incoterms 2020). */
export function buyerPays(term: Incoterm) {
  return {
    exportCharges: term === "EXW",
    freight: ["EXW", "FCA", "FAS", "FOB"].includes(term),
    insurance: ["EXW", "FCA", "FAS", "FOB", "CFR", "CPT"].includes(term),
    importDutyAndTax: term !== "DDP",
    destinationCharges: term !== "DDP" && term !== "DPU",
  };
}

/** Countries whose customs value goods without the international freight and insurance (FOB valuation). */
export const FOB_VALUATION = new Set(["US", "CA", "AU", "NZ"]);

export interface LandedInput {
  incoterm: Incoterm;
  destination: string; // ISO alpha-2, decides the customs value basis
  quantityKg: number;
  /** Seller's price per tonne, in minor units of priceCurrency. */
  priceMinorPerTonne: number;
  priceCurrency: string;
  /** Costs the buyer enters, for the whole shipment, in minor units of costCurrency. */
  costCurrency: string;
  exportChargesMinor?: number; // EXW only: loading, export clearance, origin port
  freightMinor?: number; // main carriage when the buyer pays it
  insuranceBps?: number; // cargo insurance premium on 110% of the insured value (default 30 = 0.30%)
  dutyBps?: number; // import duty, from the destination's tariff
  vatBps?: number; // import VAT or GST (often recoverable for a registered importer)
  destinationChargesMinor?: number; // port handling, clearance agent, inspection
  inlandMinor?: number; // delivery from the port to the buyer's door
  /** FarmExc's fee to the buyer, in basis points of the goods amount (platform fee × buyer share). */
  buyerFeeBps?: number;
  buyerCurrency: string;
}

export interface LandedLine {
  key: string;
  label: string;
  minor: number; // buyer currency
  note?: string;
}

export interface LandedResult {
  currency: string;
  lines: LandedLine[];
  /** Costs the seller's price already covers under the Incoterm. */
  included: string[];
  goodsMinor: number;
  customsValueMinor: number;
  totalMinor: number;
  perTonneMinor: number;
  perKgMinor: number;
  notes: string[];
}

export class LandedCostError extends Error {}

const bps = (amount: number, rate: number) => Number(divRound(BigInt(amount) * BigInt(Math.round(rate)), 10_000n));

function checkInt(name: string, v: number | undefined, max = Number.MAX_SAFE_INTEGER) {
  if (v === undefined) return;
  if (!Number.isSafeInteger(v) || v < 0 || v > max) throw new LandedCostError(`${name} must be a whole, non-negative number`);
}

/** Works out the landed cost. Throws LandedCostError for bad input or a currency without a rate. */
export function landedCost(input: LandedInput, fx: FxRates | null | undefined): LandedResult {
  const i = { insuranceBps: 30, dutyBps: 0, vatBps: 0, buyerFeeBps: 0, ...input };
  if (!INCOTERMS.includes(i.incoterm)) throw new LandedCostError("unknown Incoterm");
  checkInt("quantity", i.quantityKg, 1e12);
  if (i.quantityKg <= 0) throw new LandedCostError("quantity must be more than 0 kg");
  checkInt("price", i.priceMinorPerTonne);
  for (const [k, v] of [
    ["export charges", i.exportChargesMinor],
    ["freight", i.freightMinor],
    ["destination charges", i.destinationChargesMinor],
    ["inland delivery", i.inlandMinor],
  ] as const)
    checkInt(k, v);
  for (const [k, v] of [
    ["insurance", i.insuranceBps],
    ["duty", i.dutyBps],
    ["tax", i.vatBps],
    ["fee", i.buyerFeeBps],
  ] as const)
    checkInt(`${k} rate`, v, 100_000);

  const cur = i.buyerCurrency.toUpperCase();
  const conv = (minor: number | undefined, from: string, what: string): number => {
    if (!minor) return 0;
    const out = convertMinor(minor, from, cur, fx);
    if (out === null) throw new LandedCostError(`no exchange rate to turn ${from} ${what} into ${cur}`);
    return out;
  };
  const pays = buyerPays(i.incoterm);
  const goodsInPriceCur = Number(divRound(BigInt(i.quantityKg) * BigInt(i.priceMinorPerTonne), 1000n));
  const goods = conv(goodsInPriceCur, i.priceCurrency, "price");
  const exportCharges = pays.exportCharges ? conv(i.exportChargesMinor, i.costCurrency, "export charges") : 0;
  const freight = pays.freight ? conv(i.freightMinor, i.costCurrency, "freight") : 0;
  const insured = Number(divRound(BigInt(goods + exportCharges + freight) * 110n, 100n));
  const insurance = pays.insurance ? bps(insured, i.insuranceBps) : 0;

  const fobValuation = FOB_VALUATION.has(i.destination.toUpperCase());
  const notes: string[] = [];
  // Customs value: CIF (most of the world) or FOB (US, Canada, Australia, New Zealand). Under C
  // and D terms the price already holds the freight; it is not split out, so FOB countries'
  // duty comes out slightly high, which the note says.
  let customsValue = goods + exportCharges + (fobValuation ? 0 : freight + insurance);
  if (fobValuation && !pays.freight) notes.push("This country charges duty without the sea freight, which is inside this price: the duty shown is slightly high.");
  if (!pays.importDutyAndTax) customsValue = 0;
  const duty = pays.importDutyAndTax ? bps(customsValue, i.dutyBps) : 0;
  const vatBase = goods + exportCharges + freight + insurance + duty;
  const vat = pays.importDutyAndTax ? bps(vatBase, i.vatBps) : 0;
  if (vat > 0) notes.push("Import VAT or GST is usually reclaimable by a VAT-registered importer; it is still cash you pay at the border.");
  const destCharges = pays.destinationCharges ? conv(i.destinationChargesMinor, i.costCurrency, "destination charges") : 0;
  const inland = conv(i.inlandMinor, i.costCurrency, "inland delivery");
  const fee = bps(goods, i.buyerFeeBps);

  const lines: LandedLine[] = [{ key: "goods", label: `Goods (${i.incoterm} price)`, minor: goods }];
  const add = (key: string, label: string, minor: number, note?: string) => {
    if (minor > 0) lines.push({ key, label, minor, note });
  };
  add("export", "Export loading and clearance", exportCharges);
  add("freight", "International freight", freight);
  add("insurance", "Cargo insurance", insurance, `${(i.insuranceBps / 100).toFixed(2)}% of 110% of goods and freight`);
  add("duty", "Import duty", duty, `${(i.dutyBps / 100).toFixed(2)}% of the customs value`);
  add("vat", "Import VAT / GST", vat, `${(i.vatBps / 100).toFixed(2)}% of the value with duty`);
  add("destination", "Port, clearance and inspection", destCharges);
  add("inland", "Delivery to your door", inland);
  add("fee", "FarmExc buyer fee", fee, `${(i.buyerFeeBps / 100).toFixed(2)}% of the goods amount, held in escrow with the price`);

  const included: string[] = [];
  if (!pays.exportCharges) included.push("export clearance");
  if (!pays.freight) included.push("international freight");
  if (!pays.insurance && i.incoterm !== "CFR" && i.incoterm !== "CPT") included.push("insurance");
  if (!pays.importDutyAndTax) included.push("import duty and tax");
  if (!pays.destinationCharges) included.push("unloading at destination");
  if (pays.freight && !i.freightMinor) notes.push(`Under ${i.incoterm} you pay the freight: enter a quote to see the real landed cost.`);
  if (pays.importDutyAndTax && !i.dutyBps) notes.push("No import duty entered: check the destination's tariff for this product (links below).");

  const total = lines.reduce((s, l) => s + l.minor, 0);
  return {
    currency: cur,
    lines,
    included,
    goodsMinor: goods,
    customsValueMinor: customsValue,
    totalMinor: total,
    perTonneMinor: Number(divRound(BigInt(total) * 1000n, BigInt(i.quantityKg))),
    perKgMinor: Number(divRound(BigInt(total), BigInt(i.quantityKg))),
    notes,
  };
}

/** Where to look up the import duty for a destination (official tariff databases, free). */
export function tariffLinks(destination: string): { label: string; href: string }[] {
  const d = destination.toUpperCase();
  const eu = ["AT", "BE", "BG", "HR", "CY", "CZ", "DK", "EE", "FI", "FR", "DE", "GR", "HU", "IE", "IT", "LV", "LT", "LU", "MT", "NL", "PL", "PT", "RO", "SK", "SI", "ES", "SE"];
  const out: { label: string; href: string }[] = [];
  if (eu.includes(d)) out.push({ label: "EU Access2Markets (duty and import rules)", href: "https://trade.ec.europa.eu/access-to-markets/en/home" });
  if (d === "US") out.push({ label: "US Harmonized Tariff Schedule (USITC)", href: "https://hts.usitc.gov/" });
  if (d === "GB") out.push({ label: "UK Trade Tariff", href: "https://www.trade-tariff.service.gov.uk/" });
  out.push({ label: "ITC Market Access Map (all countries)", href: "https://www.macmap.org/" });
  out.push({ label: "WTO Tariff & Trade Data", href: "https://ttd.wto.org/" });
  return out;
}

/** Percent typed as "0.3" or "12.5" → basis points; null if not a number with at most 2 decimals. */
export function pctToBps(s: string): number | null {
  const t = s.trim();
  if (t === "") return 0;
  if (!/^\d{1,3}(\.\d{1,2})?$/.test(t)) return null;
  const [w, f = ""] = t.split(".");
  return Number(w) * 100 + Number((f + "00").slice(0, 2));
}

/** Tonnes typed as "25" or "2.5" → kg. */
export function tonnesToKg(s: string): number | null {
  const t = s.trim().replace(/,/g, "");
  if (!/^\d{1,9}(\.\d{1,3})?$/.test(t)) return null;
  const [w, f = ""] = t.split(".");
  return Number(w) * 1000 + Number((f + "000").slice(0, 3));
}
