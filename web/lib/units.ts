// Weight units farmers and traders actually price in. Each unit's weight is an integer number of
// milligrams so conversions stay exact (D3). A bushel weighs differently per crop (USDA standard
// test weights), so bushels are separate units.

export interface Unit {
  code: string;
  label: string; // short English label, e.g. "90 kg bag"
  mg: number; // milligrams in one unit
}

const LB_MG = 453_592.37;

export const UNITS: Unit[] = [
  { code: "kg", label: "kg", mg: 1_000_000 },
  { code: "t", label: "tonne", mg: 1_000_000_000 },
  { code: "q", label: "quintal (100 kg)", mg: 100_000_000 },
  { code: "bag25", label: "25 kg bag", mg: 25_000_000 },
  { code: "bag50", label: "50 kg bag", mg: 50_000_000 },
  { code: "bag60", label: "60 kg bag", mg: 60_000_000 },
  { code: "bag90", label: "90 kg bag", mg: 90_000_000 },
  { code: "bag100", label: "100 kg bag", mg: 100_000_000 },
  { code: "arroba", label: "arroba (15 kg)", mg: 15_000_000 },
  { code: "crate10", label: "10 kg crate", mg: 10_000_000 },
  { code: "crate20", label: "20 kg crate", mg: 20_000_000 },
  { code: "lb", label: "lb", mg: 453_592 },
  { code: "cwt", label: "cwt (100 lb)", mg: Math.round(100 * LB_MG) },
  { code: "bu60", label: "bushel (wheat, soybeans: 60 lb)", mg: Math.round(60 * LB_MG) },
  { code: "bu56", label: "bushel (corn, sorghum: 56 lb)", mg: Math.round(56 * LB_MG) },
  { code: "bu48", label: "bushel (barley: 48 lb)", mg: Math.round(48 * LB_MG) },
];

export const unitOf = (code: string): Unit => UNITS.find((u) => u.code === code) ?? UNITS[0]!;

const TONNE_MG = 1_000_000_000n;

/** Price per tonne (minor units) → price per unit (minor units), rounded half away from zero. */
export function perTonneToUnit(minorPerT: number, unit: string): number {
  const mg = BigInt(unitOf(unit).mg);
  const num = BigInt(minorPerT) * mg;
  const q = num / TONNE_MG;
  const r = num % TONNE_MG;
  const abs = r < 0n ? -r : r;
  return Number(abs * 2n >= TONNE_MG ? q + (num < 0n ? -1n : 1n) : q);
}

/** Price per unit (minor units) → price per tonne (minor units). */
export function unitToPerTonne(minorPerUnit: number, unit: string): number {
  const mg = BigInt(unitOf(unit).mg);
  const num = BigInt(minorPerUnit) * TONNE_MG;
  const q = num / mg;
  return Number((num % mg) * 2n >= mg ? q + 1n : q);
}

/** Quantity in kg → quantity in a unit, to two decimals for display. */
export function kgToUnits(kg: number, unit: string): number {
  return Math.round((kg * 1_000_000 * 100) / unitOf(unit).mg) / 100;
}

/** Quantity in a unit → whole kg. */
export function unitsToKg(n: number, unit: string): number {
  return Math.round((n * unitOf(unit).mg) / 1_000_000);
}

const GRAIN_GROUPS = new Set(["cereals", "pulses", "oilcrops", "oilseeds"]);

/**
 * The unit a farmer in a country most likely prices a product in. Grains: quintal in South
 * Asia, 90 kg bag in East Africa, bushel in the US, tonne elsewhere; coffee 60 kg bags; fruit and
 * vegetables per kg (lb in the US).
 */
export function defaultUnit(country: string | undefined, group?: string, slug?: string): string {
  const c = (country ?? "").toUpperCase();
  if (slug && /coffee/.test(slug)) return c === "BR" ? "bag60" : "bag60";
  if (group && GRAIN_GROUPS.has(group)) {
    if (["IN", "PK", "NP", "BD", "ET"].includes(c)) return "q";
    if (["KE", "UG", "TZ", "RW", "BI", "MW", "ZM"].includes(c)) return "bag90";
    if (c === "US") {
      if (slug && /maize|corn|sorghum/.test(slug)) return "bu56";
      if (slug && /barley/.test(slug)) return "bu48";
      return "bu60";
    }
    return "t";
  }
  if (c === "US") return "lb";
  return "kg";
}
