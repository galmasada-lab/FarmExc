import { call, type Fetch } from "./api";

// FAOSTAT production and producer prices (server/internal/marketintel/faostat.go) for the product
// pages. Values arrive in hundredths of the unit: tonnes, hectares, kg/ha, head, USD/t.

export interface FAOYear {
  year: number;
  production?: number;
  area?: number;
  yield?: number;
  stocks?: number;
  price?: number;
  priceLw?: number;
}

export interface FAOCountry {
  country: string;
  latest: FAOYear;
  prev?: FAOYear;
}

export interface FAOProduct {
  item: number;
  world: FAOYear[];
  producers: FAOCountry[];
  prices: FAOCountry[];
  updated: Record<string, string>;
  attribution: string;
}

export interface FAOCountryItem {
  item: number;
  measure: "production" | "stocks";
  year: number;
  value: number;
  world?: number;
  rank: number;
}

export const getFAOProduct = (item: number, f?: Fetch) => call<FAOProduct>(`/api/v1/products/${item}`, {}, f);
export const getFAOProductCountry = (item: number, country: string, f?: Fetch) =>
  call<FAOYear[]>(`/api/v1/products/${item}/countries/${encodeURIComponent(country)}`, {}, f);
export const getFAOCountryItems = (country: string, f?: Fetch) => call<FAOCountryItem[]>(`/api/v1/countries/${encodeURIComponent(country)}/products`, {}, f);

/** The volume measure of a year: production in tonnes, or head of live animals. */
export const volume = (y: FAOYear | undefined, animals: boolean) => (y ? (animals ? y.stocks : y.production) : undefined);

/** Whole units from hundredths (volumes are counted, not money: rounding to the unit is exact enough). */
export const whole = (h: number) => Math.round(h / 100);

/** "798.5 million" style, in the reader's language. */
export function compact(h: number, lang: string): string {
  try {
    return new Intl.NumberFormat(lang, { notation: "compact", maximumFractionDigits: 1 }).format(whole(h));
  } catch {
    return whole(h).toLocaleString("en-US");
  }
}

/** Grouped whole number in the reader's language. */
export function grouped(h: number, lang: string): string {
  try {
    return new Intl.NumberFormat(lang, { maximumFractionDigits: 0 }).format(whole(h));
  } catch {
    return whole(h).toLocaleString("en-US");
  }
}

/** Change in tenths of a percent from prev to now, or null. */
export function permille(now: number | undefined, prev: number | undefined): number | null {
  if (now === undefined || prev === undefined || prev === 0) return null;
  return Math.round(((now - prev) * 1000) / Math.abs(prev));
}

/** Share of part in whole, in tenths of a percent, or null. */
export function sharePermille(part: number | undefined, all: number | undefined): number | null {
  if (part === undefined || !all) return null;
  return Math.round((part * 1000) / all);
}

/** "12.3%" from tenths of a percent. */
export function pct(pm: number | null, signed = false): string {
  if (pm === null) return "–";
  const sign = signed ? (pm > 0 ? "+" : pm < 0 ? "−" : "") : pm < 0 ? "−" : "";
  const a = Math.abs(pm);
  return `${sign}${Math.floor(a / 10)}.${a % 10}%`;
}

/** Official market-data commodity ids (marketintel commodities.go) by FAOSTAT item code. */
export const ITEM_COMMODITY: Record<number, string> = {
  15: "wheat", 56: "maize", 446: "maize", 27: "rice", 44: "barley", 83: "sorghum", 79: "millet", 236: "soybeans", 237: "soybean_oil",
  257: "palm_oil", 254: "palm_oil", 268: "sunflower_oil", 261: "olive_oil", 260: "olive_oil", 270: "canola", 271: "canola",
  162: "sugar", 156: "sugar", 157: "sugar", 656: "coffee", 661: "cocoa", 667: "tea", 675: "tea", 767: "cotton", 328: "cotton",
  242: "groundnuts", 176: "beans", 181: "beans", 187: "beans", 191: "beans", 195: "beans", 197: "beans", 201: "beans", 211: "beans",
  388: "tomatoes", 116: "potatoes", 403: "onions", 402: "onions", 125: "cassava", 486: "bananas", 489: "bananas", 490: "oranges",
  882: "milk", 1780: "milk", 1062: "eggs", 1783: "eggs", 867: "beef", 866: "beef", 1806: "beef", 1035: "pork", 1034: "pork",
  1058: "chicken", 1057: "chicken", 1808: "chicken", 977: "lamb", 1017: "lamb", 976: "lamb", 1016: "lamb", 1807: "lamb",
  358: "vegetables", 426: "vegetables", 397: "vegetables", 401: "vegetables", 430: "vegetables", 393: "vegetables",
  373: "vegetables", 399: "vegetables", 1735: "vegetables", 1717: "cereals",
};

/** Surplus-rescue product codes (server/internal/rescue/catalog.go) by FAOSTAT item code. */
export const ITEM_RESCUE: Record<number, string> = {
  116: "potato", 388: "tomato", 403: "onion", 490: "citrus", 495: "citrus", 497: "citrus", 507: "citrus", 512: "citrus",
  577: "dates", 15: "wheat", 56: "maize", 27: "rice",
};

/** FarmExc exchange products (lib/products.ts) by FAOSTAT item code. */
export const ITEM_EXCHANGE: Record<number, string[]> = {
  15: ["WHT"], 56: ["CRN"], 236: ["SOY"], 27: ["RCE"], 44: ["BRL"], 270: ["CNL"], 656: ["KCA"], 661: ["CCO"], 162: ["SGR"],
  156: ["SGR"], 157: ["SGR"], 767: ["CTN"], 328: ["CTN"], 261: ["OLV"], 577: ["DTE"], 490: ["OJC"], 866: ["LCT", "FCT"],
  867: ["LCT", "FCT"], 1034: ["LHG"], 1035: ["LHG"], 882: ["MLK"],
};
