import Link from "next/link";
import { Logo } from "./Logo";
import { NAV, POLICIES } from "@/lib/nav";

export function SiteFooter() {
  return (
    <footer className="mt-16 border-t border-line bg-surface">
      <div className="mx-auto grid max-w-page gap-8 px-4 py-10 md:grid-cols-[1.2fr_1fr]">
        <div className="space-y-3">
          <Logo />
          <p className="max-w-prose text-sm text-muted">
            FarmExc is a simulated exchange for agricultural commodities: spot, futures, livestock, farm inputs and
            freight. Every balance, order and trade on this site uses paper money. Prices come from the simulation and
            are not market quotes.
          </p>
        </div>
        <div className="flex flex-wrap gap-x-16 gap-y-8 md:justify-self-end">
          <nav aria-label="Footer">
            <h2 className="text-xs font-semibold uppercase tracking-wide text-muted">FarmExc</h2>
            <ul className="mt-3 space-y-2 text-sm">
              {NAV.map((n) => (
                <li key={n.href} className={n.exchange ? "exchange-only" : undefined}>
                  <Link href={n.href} className="text-muted hover:text-fg">
                    {n.label}
                  </Link>
                </li>
              ))}
            </ul>
          </nav>
          <nav aria-label="Policies">
            <h2 className="text-xs font-semibold uppercase tracking-wide text-muted">Policies</h2>
            <ul className="mt-3 space-y-2 text-sm">
              {POLICIES.map((n) => (
                <li key={n.href}>
                  <Link href={n.href} className="text-muted hover:text-fg">
                    {n.label}
                  </Link>
                </li>
              ))}
            </ul>
          </nav>
        </div>
      </div>
      <div className="border-t border-line">
        <p className="mx-auto max-w-page px-4 py-4 text-xs text-muted">
          Simulation mode. Not an offer to buy or sell any commodity or financial instrument. FarmExc does not accept
          deposits.
        </p>
      </div>
    </footer>
  );
}
