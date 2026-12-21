/**
 * Primary navigation. Only pages that exist are listed; screens are added as they are built.
 * Entries marked `more` sit under "More" in the desktop bar so it fits at 1280px; the phone menu
 * and the footer list everything. Entries marked `exchange` are hidden in the simple farmer view.
 */
export const NAV: { href: string; label: string; more?: true; exchange?: true }[] = [
  { href: "/", label: "Home" },
  { href: "/markets/", label: "Markets", exchange: true },
  { href: "/board/", label: "Buy & sell" },
  { href: "/trade/", label: "Trade", exchange: true },
  { href: "/portfolio/", label: "Portfolio", more: true, exchange: true },
  { href: "/deals/", label: "My deals", more: true },
  { href: "/landed-cost/", label: "Landed cost", more: true },
  { href: "/farmers/", label: "For farmers" },
  { href: "/rescue/", label: "No Harvest Wasted" },
  { href: "/land/", label: "Land & investors", more: true },
  { href: "/inputs/", label: "Inputs & finance", more: true },
  { href: "/products/", label: "Products" },
  { href: "/markets/official/", label: "Official prices" },
  { href: "/food-index/", label: "Food index" },
  { href: "/taxes/", label: "VAT by country", more: true },
  { href: "/countries/", label: "Countries", more: true },
  { href: "/weather/", label: "Weather", more: true },
  { href: "/start/", label: "Open account" },
  { href: "/simulation/", label: "How the simulation works", more: true },
];

/** Policy pages, linked from the footer. */
export const POLICIES: { href: string; label: string }[] = [
  { href: "/data/", label: "Your data" },
  { href: "/fees/", label: "Fees" },
  { href: "/join/", label: "Join the launch list" },
  { href: "/contracts/standard/", label: "Standard contract (draft)" },
  { href: "/developers/", label: "API for buyers" },
];
