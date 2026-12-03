import Link from "next/link";

/**
 * The simulation notice (ARCHITECTURE.md D1). It is part of the sticky site header, so it stays on
 * screen on every page at every width; e2e/shell.spec.ts checks that.
 */
export function SimBanner() {
  return (
    <div
      id="sim-banner"
      role="note"
      aria-label="Simulation notice"
      data-testid="sim-banner"
      className="bg-sim text-sim-fg"
    >
      <div className="mx-auto flex max-w-page items-center justify-center gap-2 px-4 py-1.5 text-center text-xs font-semibold sm:text-sm">
        <svg aria-hidden="true" viewBox="0 0 20 20" className="h-4 w-4 shrink-0 fill-current">
          <path d="M10 1.5 19 17.5H1L10 1.5Zm-1 6v5h2v-5H9Zm0 6.5v2h2v-2H9Z" />
        </svg>
        <span>
          <span className="uppercase tracking-wide">Simulated market</span>
          <span className="hidden sm:inline"> — paper money only; no real trading, deposits or payouts.</span>
          <span className="sm:hidden"> · paper money only</span>
        </span>
        <Link href="/simulation/" className="shrink-0 underline underline-offset-2 hover:no-underline">
          Learn more
        </Link>
      </div>
    </div>
  );
}
