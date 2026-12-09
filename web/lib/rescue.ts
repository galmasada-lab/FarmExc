// No Harvest Wasted (ARCHITECTURE.md §12; server/internal/rescue, api/rescue.go). Simulation mode:
// every lot, option, plan and impact figure is simulated (D1). Money is integer cents per tonne.
import { call, type Fetch } from "./api";
import { COUNTRIES } from "./countries";

export type Kind = "commercial" | "processor" | "humanitarian" | "food_bank" | "feed_compost";
export type Storage = "cold" | "ambient";

export const KIND_LABEL: Record<Kind, string> = {
  commercial: "Commercial buyer",
  processor: "Processor",
  humanitarian: "Humanitarian buyer",
  food_bank: "Food bank",
  feed_compost: "Feed, biogas or compost",
};

export interface Point {
  latE6: number;
  lonE6: number;
}

export interface Location {
  name: string;
  point: Point;
  country: string;
  port?: string;
  airport?: string;
}

export interface CatalogEntry {
  code: string;
  name: string;
  pathways: string[];
}

/** Farm-level traceability (R1) and the co-op member a lot belongs to (R2). All optional. */
export interface Trace {
  farmId?: string;
  plot?: Point[];
  memberId?: string;
}

export interface LotInput {
  product: string;
  variety: string;
  grade: string;
  kg: number;
  location: Location;
  storage: Storage;
  storageTempC: number;
  harvestedOn: string; // YYYY-MM-DD
  sellBy?: string;
  floorCentsPerT: number;
  trace?: Trace;
}

export interface Lot {
  id: string;
  owner: string;
  product: string;
  variety?: string;
  grade: string;
  kg: number;
  location: Location;
  storage: Storage;
  storageTempC: number;
  harvestedAt: string;
  sellBy?: string;
  floorCentsPerT: number;
  status: "open" | "withdrawn" | "sold";
  /** kg already sold through offers or standing orders; kg is what is left */
  soldKg?: number;
  createdMs: number;
  daysLeft: number;
  daysLeftCold: number;
  simulated: boolean;
  trace?: Trace;
}

export interface Quote {
  route: string;
  mode: string;
  days: number;
  reefer: boolean;
  estimate: boolean;
}

export interface Option {
  lotId: string;
  destId: string;
  destName: string;
  kind: Kind;
  pathway: string;
  quote: Quote;
  arrivalDays: number;
  daysLeftAtArrival: number;
  priceCentsPerT: number;
  prepCentsPerT: number;
  freightCentsPerT: number;
  dutyCentsPerT: number;
  spoilageCentsPerT: number;
  riskCentsPerT: number;
  /** The seller's platform fee per tonne (unified fee engine); 0 while the farmers' first year is free. */
  feeCentsPerT: number;
  /** Why the seller's fee is waived (farmer_first_year), if it is. */
  feeWaiver?: string;
  /** The buyer's part of the platform fee per tonne, on top of the price. */
  buyerFeeCentsPerT?: number;
  netCentsPerT: number;
  corridor: string;
  documents?: string[];
  flags?: string[];
  fallback?: boolean;
  /** The buyer's counterparty grade: A–D, or "new" below 3 finished deals (FarmExc buyers only). */
  buyerGrade?: string;
}

export interface Rejection {
  destId: string;
  reason: string;
}

export interface Valuation {
  lot: Lot;
  options: Option[];
  rejections: Rejection[];
  simulated: boolean;
}

export interface FeedItem {
  id: string;
  product: string;
  variety?: string;
  grade: string;
  kg: number;
  country: string;
  port?: string;
  storage: Storage;
  daysLeft: number;
  createdMs: number;
  /** The lot carries a farm ID or plot; the buyer receives it with the shipment. */
  traceable?: boolean;
  simulated: boolean;
}

export interface PublicImpact {
  rescuedKg: number;
  foodKg: number;
  feedCompostKg: number;
  farmerCents: number;
  meals: number;
  openLots: number;
  planMs: number;
  simulated: boolean;
}

export const getCatalog = (signal?: AbortSignal, f?: Fetch) => call<CatalogEntry[]>("/api/v1/rescue/catalog", { signal }, f);
export const getFeed = (signal?: AbortSignal, f?: Fetch) => call<FeedItem[]>("/api/v1/rescue/feed", { signal }, f);
export const getImpact = (signal?: AbortSignal, f?: Fetch) => call<PublicImpact>("/api/v1/rescue/impact", { signal }, f);
export const getMyLots = (token: string, signal?: AbortSignal, f?: Fetch) => call<Lot[]>("/api/v1/rescue/lots", { token, signal }, f);
export const submitLot = (token: string, lot: LotInput, f?: Fetch) =>
  call<Lot>("/api/v1/rescue/lots", { token, method: "POST", body: JSON.stringify(lot) }, f);
export const getOptions = (token: string, id: string, signal?: AbortSignal, f?: Fetch) =>
  call<Valuation>(`/api/v1/rescue/lots/${encodeURIComponent(id)}/options`, { token, signal }, f);
export const withdrawLot = (token: string, id: string, f?: Fetch) =>
  call<Lot>(`/api/v1/rescue/lots/${encodeURIComponent(id)}/withdraw`, { token, method: "POST" }, f);

/** "52,000 kg" below 10 t, "52 t" / "1,250.5 t" above. */
export function formatKg(kg: number): string {
  if (kg < 10_000) return `${kg.toLocaleString("en-US")} kg`;
  const t = Math.trunc(kg / 100) / 10;
  return `${t.toLocaleString("en-US", { maximumFractionDigits: 1 })} t`;
}

/** Cents per tonne as US$ per kg with 3 decimals: 12446 → "$0.124/kg". Negative shows a minus. */
export function formatPerKg(centsPerT: number): string {
  const neg = centsPerT < 0;
  const milli = Math.round(Math.abs(centsPerT) / 100); // tenths of a cent per kg = $0.001
  const s = `$${Math.trunc(milli / 1000)}.${String(milli % 1000).padStart(3, "0")}/kg`;
  return neg ? `−${s}` : s;
}

/** Whole dollars from cents: 1234567 → "$12,346". */
export function formatDollars(cents: number): string {
  return `$${Math.round(cents / 100).toLocaleString("en-US")}`;
}

/** Form values as typed (strings), checked here the way the server checks them. */
export interface LotForm {
  product: string;
  variety: string;
  grade: string;
  tonnes: string;
  place: string;
  country: string;
  lat: string;
  lon: string;
  storage: Storage | "";
  tempC: string;
  harvestedOn: string;
  sellBy: string;
  floorPerKg: string;
  farmId?: string;
  /** "lat, lon" pairs separated by ";" or new lines: one point, or a polygon of 3–200. */
  plot?: string;
  memberId?: string;
}

const ID_RE = /^[\p{L}\p{N}._/-]{1,40}$/u;

/** Parses a plot: one "lat, lon" point or a polygon of 3–200, separated by ";" or new lines. */
export function parsePlot(text: string): Point[] | string {
  const parts = text
    .split(/[;\n]+/)
    .map((x) => x.trim())
    .filter(Boolean);
  if (parts.length === 2 || parts.length > 200) return "Give one point, or a polygon of 3 to 200 points.";
  const pts: Point[] = [];
  for (const x of parts) {
    const m = x.match(/^(-?\d+(?:\.\d+)?)\s*[, ]\s*(-?\d+(?:\.\d+)?)$/);
    const lat = m ? Number(m[1]) : NaN;
    const lon = m ? Number(m[2]) : NaN;
    if (!m || lat < -90 || lat > 90 || lon < -180 || lon > 180) return `“${x}” is not a latitude, longitude pair.`;
    pts.push({ latE6: Math.round(lat * 1e6), lonE6: Math.round(lon * 1e6) });
  }
  return pts;
}

const DATE_RE = /^\d{4}-\d{2}-\d{2}$/;
const KNOWN = new Set(COUNTRIES.map(([c]) => c));

/** Returns problems by field, or the lot to send when there are none. */
export function checkLot(f: LotForm, today: string): { problems: Partial<Record<keyof LotForm, string>>; lot?: LotInput } {
  const p: Partial<Record<keyof LotForm, string>> = {};
  if (!f.product) p.product = "Choose a product.";
  if (!f.grade.trim()) p.grade = "Enter the grade (e.g. A, B, C).";
  else if (f.grade.trim().length > 8) p.grade = "Use at most 8 characters.";
  if (f.variety.length > 64) p.variety = "Use at most 64 characters.";
  const t = Number(f.tonnes);
  const kg = Math.round(t * 1000);
  if (!f.tonnes.trim() || !Number.isFinite(t) || kg < 100 || kg > 100_000_000) p.tonnes = "Enter 0.1 to 100,000 tonnes.";
  if (!f.place.trim()) p.place = "Name the farm, cold store or town.";
  else if (f.place.length > 80) p.place = "Use at most 80 characters.";
  if (!KNOWN.has(f.country)) p.country = "Choose the country.";
  const lat = Number(f.lat);
  const lon = Number(f.lon);
  if (!f.lat.trim() || !Number.isFinite(lat) || lat < -90 || lat > 90) p.lat = "Latitude is −90 to 90.";
  if (!f.lon.trim() || !Number.isFinite(lon) || lon < -180 || lon > 180) p.lon = "Longitude is −180 to 180.";
  if (f.storage !== "cold" && f.storage !== "ambient") p.storage = "Choose how it is stored.";
  const temp = Number(f.tempC);
  if (!f.tempC.trim() || !Number.isInteger(temp) || temp < -30 || temp > 50) p.tempC = "Whole degrees, −30 to 50.";
  if (!DATE_RE.test(f.harvestedOn) || f.harvestedOn > today) p.harvestedOn = "Harvest date cannot be in the future.";
  if (f.sellBy && (!DATE_RE.test(f.sellBy) || f.sellBy <= today)) p.sellBy = "Must be after today.";
  const floor = f.floorPerKg.trim() ? Number(f.floorPerKg) : 0;
  if (!Number.isFinite(floor) || floor < 0 || floor > 1000) p.floorPerKg = "Enter a price per kg, or leave empty.";
  const trace: Trace = {};
  const farmId = f.farmId?.trim() ?? "";
  if (farmId && !ID_RE.test(farmId)) p.farmId = "1–40 letters, digits, . _ / or -.";
  else if (farmId) trace.farmId = farmId;
  if (f.plot?.trim()) {
    const plot = parsePlot(f.plot);
    if (typeof plot === "string") p.plot = plot;
    else trace.plot = plot;
  }
  if (f.memberId) trace.memberId = f.memberId;
  if (Object.keys(p).length) return { problems: p };
  return {
    problems: p,
    lot: {
      product: f.product,
      variety: f.variety.trim(),
      grade: f.grade.trim(),
      kg,
      location: { name: f.place.trim(), country: f.country, point: { latE6: Math.round(lat * 1e6), lonE6: Math.round(lon * 1e6) } },
      storage: f.storage as Storage,
      storageTempC: temp,
      harvestedOn: f.harvestedOn,
      ...(f.sellBy ? { sellBy: f.sellBy } : {}),
      floorCentsPerT: Math.round(floor * 100_000), // $/kg → cents per tonne
      ...(Object.keys(trace).length ? { trace } : {}),
    },
  };
}
