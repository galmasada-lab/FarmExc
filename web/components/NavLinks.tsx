"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useRef } from "react";
import { NAV } from "@/lib/nav";

const item = (active: boolean) =>
  `whitespace-nowrap rounded-md px-2.5 py-2 text-sm font-medium ${active ? "bg-raised text-fg" : "text-muted hover:bg-raised hover:text-fg"}`;

export function NavLinks() {
  const path = usePathname();
  const more = useRef<HTMLDetailsElement>(null);
  useEffect(() => {
    if (more.current) more.current.open = false;
  }, [path]);
  // The longest matching entry wins, so /markets/official/ is not also "Markets".
  const matches = (h: string) => path === h || (h !== "/" && path.startsWith(h));
  const isActive = (h: string) => matches(h) && !NAV.some((o) => o.href.length > h.length && matches(o.href));
  const extra = NAV.filter((n) => n.more);
  return (
    <nav aria-label="Main" className="hidden xl:block">
      <ul className="flex items-center gap-0.5">
        {NAV.filter((n) => !n.more).map((n) => (
          <li key={n.href} className={n.exchange ? "exchange-only" : undefined}>
            <Link href={n.href} aria-current={isActive(n.href) ? "page" : undefined} className={item(isActive(n.href))}>
              {n.label}
            </Link>
          </li>
        ))}
        {extra.length > 0 && (
          <li>
            <details ref={more} className="relative">
              <summary className={`cursor-pointer list-none [&::-webkit-details-marker]:hidden ${item(extra.some((n) => isActive(n.href)))}`}>More ▾</summary>
              <ul className="absolute right-0 top-11 z-10 w-60 rounded-lg border border-line bg-surface p-2 shadow-lg">
                {extra.map((n) => (
                  <li key={n.href} className={n.exchange ? "exchange-only" : undefined}>
                    <Link href={n.href} aria-current={isActive(n.href) ? "page" : undefined} className={`block ${item(isActive(n.href))}`}>
                      {n.label}
                    </Link>
                  </li>
                ))}
              </ul>
            </details>
          </li>
        )}
      </ul>
    </nav>
  );
}
