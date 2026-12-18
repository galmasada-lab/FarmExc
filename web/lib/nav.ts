/** Primary navigation. Only pages that exist are listed; screens are added as they are built. */
export const NAV: { href: string; label: string }[] = [
  { href: "/", label: "Home" },
  { href: "/markets/", label: "Markets" },
  { href: "/trade/", label: "Trade" },
  { href: "/portfolio/", label: "Portfolio" },
  { href: "/farmers/", label: "For farmers" },
  { href: "/rescue/", label: "No Harvest Wasted" },
  { href: "/markets/official/", label: "Official prices" },
  { href: "/weather/", label: "Weather" },
  { href: "/start/", label: "Open account" },
  { href: "/simulation/", label: "How the simulation works" },
];

/** Policy pages, linked from the footer. */
export const POLICIES: { href: string; label: string }[] = [
  { href: "/data/", label: "Your data" },
  { href: "/fees/", label: "Fees" },
  { href: "/join/", label: "Join the launch list" },
];
