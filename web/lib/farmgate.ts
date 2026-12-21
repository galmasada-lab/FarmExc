import { call, type Fetch } from "./api";

// Farm-gate net price (api/farmgate.go): the official market price of a product in a country,
// less trucking (an estimate) and the market's commission, in minor units of the local currency
// per kg.

export interface StagePrice {
  stage: "producer" | "wholesale" | "retail";
  currency: string;
  minorPerKg: number;
  series: number;
  newest: string;
  sources: string[];
  attribution: string[];
}

export interface FarmGate {
  country: string;
  fao: number;
  currency: string;
  basis: "producer" | "wholesale";
  marketMinorPerKg: number;
  transportMinorPerKg: number;
  commissionMinorPerKg: number;
  farmexcFeeMinorPerKg: number;
  netMinorPerKg: number;
  km: number;
  loadKg: number;
  commissionPct: number;
  stages: StagePrice[];
  fxNote?: string;
  estimate: string;
}

export const getFarmGate = (q: { fao: number; country: string; km?: number; loadKg?: number; commissionPct?: number }, f?: Fetch) => {
  const p = new URLSearchParams({ fao: String(q.fao), country: q.country });
  if (q.km !== undefined) p.set("km", String(q.km));
  if (q.loadKg !== undefined) p.set("loadKg", String(q.loadKg));
  if (q.commissionPct !== undefined) p.set("commissionPct", String(q.commissionPct));
  return call<FarmGate>(`/api/v1/farmgate?${p}`, {}, f);
};

/** Minor units per kg → minor units per unit of `mg` milligrams. */
export const perKgToUnit = (minorPerKg: number, mg: number) => Math.round((minorPerKg * mg) / 1_000_000);
