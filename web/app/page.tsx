import Link from "next/link";
import { Heatmap } from "@/components/market/Heatmap";
import { InstrumentsProvider } from "@/components/market/InstrumentsContext";
import { MarketNotice } from "@/components/market/MarketNotice";
import { Ticker } from "@/components/market/Ticker";
import { PRODUCTS } from "@/lib/products";

const HOW = [
  ["Open a paper account", "Pick a name and receive $1,000,000 in paper money. No email, card or deposit."],
  ["Read the market", "Front-month prices, a heatmap of the day's moves and every contract's specification."],
  [
    "Trade like an exchange member",
    "Orders are matched, margined, settled daily and delivered through receipts and escrow.",
  ],
] as const;

export default function Home() {
  return (
    <InstrumentsProvider>
      <Ticker />
      <div className="mx-auto max-w-page px-4">
        <section className="grid gap-10 py-12 md:py-16 lg:grid-cols-[1.1fr_1fr] lg:items-center">
          <div className="space-y-6">
            <p className="inline-flex items-center gap-2 rounded-full border border-line bg-surface px-3 py-1 text-xs font-medium text-muted">
              <span className="h-2 w-2 rounded-full bg-sim" aria-hidden="true" />
              Simulated market · paper money
            </p>
            <h1 className="text-4xl font-bold tracking-tight sm:text-5xl">
              One exchange for the world&apos;s farm commodities.
            </h1>
            <p className="max-w-xl text-lg text-muted">
              Trade spot and futures on grains, softs, livestock, farm inputs, water and freight. All contracts are in
              metric tonnes and US dollars, cleared with margin and settled through warehouse receipts and escrow.
            </p>
            <div className="flex flex-wrap gap-3">
              <Link
                href="/start/"
                className="rounded-md bg-brand px-5 py-2.5 text-sm font-semibold text-brand-fg hover:opacity-90"
              >
                Open a paper account
              </Link>
              <Link
                href="/markets/"
                className="rounded-md border border-line bg-surface px-5 py-2.5 text-sm font-semibold hover:bg-raised"
              >
                Browse contracts
              </Link>
            </div>
          </div>
          <dl className="grid grid-cols-2 gap-3 sm:gap-4">
            {[
              [String(PRODUCTS.length), "products"],
              ["4", "market groups"],
              ["12", "months of futures listed"],
              ["$1,000,000", "paper money to start"],
            ].map(([value, label]) => (
              <div key={label} className="rounded-xl border border-line bg-surface p-4 sm:p-5">
                <dt className="text-xs uppercase tracking-wide text-muted">{label}</dt>
                <dd className="tabular mt-1 font-mono text-xl font-semibold min-[400px]:text-2xl sm:text-3xl">
                  {value}
                </dd>
              </div>
            ))}
          </dl>
        </section>

        <section aria-labelledby="today" className="space-y-4 pb-12">
          <div className="flex flex-wrap items-baseline justify-between gap-2">
            <h2 id="today" className="text-2xl font-semibold tracking-tight">
              Today&apos;s market
            </h2>
            <Link href="/markets/" className="text-sm font-medium underline underline-offset-2 hover:no-underline">
              All contracts
            </Link>
          </div>
          <MarketNotice />
          <Heatmap />
        </section>

        <section aria-labelledby="how" className="pb-16">
          <h2 id="how" className="text-2xl font-semibold tracking-tight">
            How it works
          </h2>
          <ol className="mt-4 grid gap-4 md:grid-cols-3">
            {HOW.map(([title, body], i) => (
              <li key={title} className="rounded-xl border border-line bg-surface p-5">
                <p className="font-mono text-sm text-muted">Step {i + 1}</p>
                <h3 className="mt-1 font-semibold">{title}</h3>
                <p className="mt-1 text-sm text-muted">{body}</p>
              </li>
            ))}
          </ol>
          <div className="mt-6 flex flex-wrap gap-x-6 gap-y-2">
            <Link href="/start/" className="font-semibold underline underline-offset-2 hover:no-underline">
              Open a paper account
            </Link>
            <Link href="/simulation/" className="underline underline-offset-2 hover:no-underline">
              How the simulation works
            </Link>
          </div>
        </section>

        <section aria-labelledby="launch" className="pb-16">
          <div className="flex flex-col gap-4 rounded-xl border border-line bg-surface p-5 sm:flex-row sm:items-center sm:justify-between sm:p-6">
            <div>
              <h2 id="launch" className="text-xl font-semibold tracking-tight">
                Real trading is coming
              </h2>
              <p className="mt-1 max-w-xl text-sm text-muted">
                Leave your email and we will tell you once, when FarmExc opens for real. Farmers join free for their first year.
              </p>
            </div>
            <Link
              href="/join/"
              className="shrink-0 self-start rounded-md bg-brand px-5 py-2.5 text-sm font-semibold text-brand-fg hover:opacity-90 sm:self-auto"
            >
              Join the launch list
            </Link>
          </div>
        </section>
      </div>
    </InstrumentsProvider>
  );
}
