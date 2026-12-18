"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { NAV } from "@/lib/nav";

export function NavLinks() {
  const path = usePathname();
  return (
    <nav aria-label="Main" className="hidden xl:block">
      <ul className="flex items-center gap-0.5">
        {NAV.map((n) => {
          // The longest matching entry wins, so /markets/official/ is not also "Markets".
          const matches = (h: string) => path === h || (h !== "/" && path.startsWith(h));
          const active = matches(n.href) && !NAV.some((o) => o.href.length > n.href.length && matches(o.href));
          return (
            <li key={n.href}>
              <Link
                href={n.href}
                aria-current={active ? "page" : undefined}
                className={`whitespace-nowrap rounded-md px-2.5 py-2 text-sm font-medium ${
                  active ? "bg-raised text-fg" : "text-muted hover:bg-raised hover:text-fg"
                }`}
              >
                {n.label}
              </Link>
            </li>
          );
        })}
      </ul>
    </nav>
  );
}
