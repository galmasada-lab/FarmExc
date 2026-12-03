// The 21 FarmExc products (ARCHITECTURE.md §1). products.test.ts fails if this list and the
// document disagree. Prices and ticks are integer cents per unit (D3).

export type Group = "grains" | "softs" | "livestock" | "inputs";

export interface Product {
  code: string;
  name: string;
  group: Group;
  size: string;
  unit: "t" | "ML" | "FEU";
  tickCents: number;
  dailyLimitCents: number;
  match: "FIFO" | "Pro-rata";
  settlement: string;
}

export const GROUPS: { id: Group; title: string; blurb: string }[] = [
  { id: "grains", title: "Grains & oilseeds", blurb: "Wheat, corn, soybeans, rice, barley and canola" },
  { id: "softs", title: "Softs & specialty", blurb: "Coffee, cocoa, sugar, cotton, olive oil, dates, orange juice" },
  { id: "livestock", title: "Livestock & dairy", blurb: "Live and feeder cattle, lean hogs, raw milk" },
  { id: "inputs", title: "Inputs, water & freight", blurb: "Urea, potash, water entitlements, reefer freight" },
];

export const PRODUCTS: Product[] = [
  { code: "WHT", name: "Milling wheat", group: "grains", size: "50 t", unit: "t", tickCents: 25, dailyLimitCents: 2500, match: "FIFO", settlement: "Physical, warehouse receipt" },
  { code: "CRN", name: "Yellow corn", group: "grains", size: "50 t", unit: "t", tickCents: 25, dailyLimitCents: 2000, match: "FIFO", settlement: "Physical, warehouse receipt" },
  { code: "SOY", name: "Soybeans", group: "grains", size: "50 t", unit: "t", tickCents: 25, dailyLimitCents: 4000, match: "FIFO", settlement: "Physical, warehouse receipt" },
  { code: "RCE", name: "Rough rice", group: "grains", size: "20 t", unit: "t", tickCents: 50, dailyLimitCents: 3000, match: "FIFO", settlement: "Physical, warehouse receipt" },
  { code: "BRL", name: "Feed barley", group: "grains", size: "50 t", unit: "t", tickCents: 25, dailyLimitCents: 2000, match: "FIFO", settlement: "Physical, warehouse receipt" },
  { code: "CNL", name: "Canola / rapeseed", group: "grains", size: "20 t", unit: "t", tickCents: 10, dailyLimitCents: 4500, match: "FIFO", settlement: "Physical, warehouse receipt" },
  { code: "KCA", name: "Arabica coffee (green)", group: "softs", size: "10 t", unit: "t", tickCents: 100, dailyLimitCents: 80000, match: "Pro-rata", settlement: "Physical, certified warehouse" },
  { code: "CCO", name: "Cocoa beans", group: "softs", size: "10 t", unit: "t", tickCents: 100, dailyLimitCents: 100000, match: "Pro-rata", settlement: "Physical, certified warehouse" },
  { code: "SGR", name: "Raw sugar", group: "softs", size: "50 t", unit: "t", tickCents: 10, dailyLimitCents: 4000, match: "Pro-rata", settlement: "Physical, FOB port" },
  { code: "CTN", name: "Cotton lint", group: "softs", size: "20 t", unit: "t", tickCents: 50, dailyLimitCents: 10000, match: "FIFO", settlement: "Physical, certified warehouse" },
  { code: "OLV", name: "Extra virgin olive oil", group: "softs", size: "10 t", unit: "t", tickCents: 500, dailyLimitCents: 60000, match: "FIFO", settlement: "Physical, bonded tank" },
  { code: "DTE", name: "Medjool dates", group: "softs", size: "5 t", unit: "t", tickCents: 1000, dailyLimitCents: 80000, match: "FIFO", settlement: "Spot only, cold store receipt" },
  { code: "OJC", name: "Frozen concentrated orange juice", group: "softs", size: "5 t", unit: "t", tickCents: 500, dailyLimitCents: 40000, match: "FIFO", settlement: "Physical, cold store" },
  { code: "LCT", name: "Live cattle", group: "livestock", size: "20 t live weight", unit: "t", tickCents: 100, dailyLimitCents: 15000, match: "FIFO", settlement: "Physical, approved yards" },
  { code: "FCT", name: "Feeder cattle", group: "livestock", size: "20 t live weight", unit: "t", tickCents: 100, dailyLimitCents: 20000, match: "FIFO", settlement: "Cash vs FarmExc feeder index" },
  { code: "LHG", name: "Lean hogs", group: "livestock", size: "20 t carcass", unit: "t", tickCents: 100, dailyLimitCents: 15000, match: "FIFO", settlement: "Cash vs FarmExc hog index" },
  { code: "MLK", name: "Raw milk (3.5% fat)", group: "livestock", size: "100 t", unit: "t", tickCents: 50, dailyLimitCents: 6000, match: "FIFO", settlement: "Cash vs FarmExc milk index" },
  { code: "URE", name: "Granular urea", group: "inputs", size: "100 t", unit: "t", tickCents: 50, dailyLimitCents: 6000, match: "FIFO", settlement: "Cash vs FarmExc urea index" },
  { code: "POT", name: "Potash (MOP)", group: "inputs", size: "100 t", unit: "t", tickCents: 50, dailyLimitCents: 5000, match: "FIFO", settlement: "Cash vs FarmExc potash index" },
  { code: "H2O", name: "Water entitlement", group: "inputs", size: "10 ML", unit: "ML", tickCents: 100, dailyLimitCents: 10000, match: "FIFO", settlement: "Spot transfer, jurisdiction-specific registry" },
  { code: "RFR", name: "Reefer freight (40 ft, route index)", group: "inputs", size: "1 FEU", unit: "FEU", tickCents: 500, dailyLimitCents: 50000, match: "FIFO", settlement: "Cash vs FarmExc route index" },
];

export function productsIn(group: Group): Product[] {
  return PRODUCTS.filter((p) => p.group === group);
}
