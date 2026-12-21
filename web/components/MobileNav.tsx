"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useRef } from "react";
import { NAV } from "@/lib/nav";

/** Menu for narrow screens: a native <details> disclosure, closed again after navigation. */
export function MobileNav() {
  const path = usePathname();
  const ref = useRef<HTMLDetailsElement>(null);
  useEffect(() => {
    if (ref.current) ref.current.open = false;
  }, [path]);
  return (
    <details ref={ref} className="group relative xl:hidden">
      <summary
        aria-label="Menu"
        className="flex h-9 w-9 cursor-pointer list-none items-center justify-center rounded-md border border-line text-muted hover:bg-raised hover:text-fg [&::-webkit-details-marker]:hidden"
      >
        <svg aria-hidden="true" viewBox="0 0 24 24" className="h-5 w-5 fill-none stroke-current" strokeWidth="2">
          <path d="M4 7h16M4 12h16M4 17h16" className="group-open:hidden" />
          <path d="M6 6l12 12M18 6 6 18" className="hidden group-open:block" />
        </svg>
      </summary>
      <nav aria-label="Mobile" className="absolute right-0 top-11 w-64 rounded-lg border border-line bg-surface p-2 shadow-lg">
        <ul>
          {NAV.map((n) => (
            <li key={n.href} className={n.exchange ? "exchange-only" : undefined}>
              <Link
                href={n.href}
                aria-current={path === n.href ? "page" : undefined}
                className="block rounded-md px-3 py-2 text-sm font-medium text-fg hover:bg-raised"
              >
                {n.label}
              </Link>
            </li>
          ))}
        </ul>
      </nav>
    </details>
  );
}
