import Link from "next/link";
import { Logo } from "./Logo";
import { SimBanner } from "./SimBanner";
import { ThemeToggle } from "./ThemeToggle";
import { NavLinks } from "./NavLinks";
import { MobileNav } from "./MobileNav";

export function SiteHeader() {
  return (
    <header className="sticky top-0 z-50">
      <SimBanner />
      <div className="border-b border-line bg-surface/95 backdrop-blur supports-[backdrop-filter]:bg-surface/80">
        <div className="mx-auto flex h-14 max-w-page items-center gap-4 px-4">
          <Link href="/" aria-label="FarmExc home" className="shrink-0">
            <Logo />
          </Link>
          <NavLinks />
          <div className="ml-auto flex items-center gap-2">
            <ThemeToggle />
            <MobileNav />
          </div>
        </div>
      </div>
    </header>
  );
}
