import Link from "next/link";
import { Heatmap } from "@/components/market/Heatmap";
import { InstrumentsProvider } from "@/components/market/InstrumentsContext";
import { MarketNotice } from "@/components/market/MarketNotice";
import { QuoteBoard } from "@/components/market/QuoteBoard";
import { Ticker } from "@/components/market/Ticker";

// Design direction C ("exchange + network", chosen Dec 2026): the page reads as an exchange first
// (status strip, quote board, heatmap, like CME and ICE), then as a network (search, roles, market
// intelligence, like Tridge and FBN). Everything on it links to a page that exists today.

const QUICK = [
  ["Sell a crop", "/farmers/"],
  ["Buy surplus produce", "/rescue/"],
  ["Official prices", "/markets/official/"],
  ["Weather and crop risk", "/weather/"],
] as const;

const ROLES = [
  {
    title: "Farmers",
    body: "Join with your phone in a minute, report your harvest and get matched with buyers.",
    cta: "Sell a crop",
    href: "/farmers/",
    tint: "bg-[#DDF0E3] dark:bg-[#1c3a2a]",
  },
  {
    title: "Buyers",
    body: "Processors, exporters and food banks take surplus lots before they spoil.",
    cta: "See open lots",
    href: "/rescue/",
    tint: "bg-[#E3ECF8] dark:bg-[#1d2c45]",
  },
  {
    title: "Traders",
    body: "Spot and futures with an order book, margin, daily settlement and delivery.",
    cta: "Open the exchange",
    href: "/trade/",
    tint: "bg-[#FFF0D1] dark:bg-[#3d3216]",
  },
  {
    title: "Investors",
    body: "Farms looking for a partner, input credit requests and official prices with weather and crop risk.",
    cta: "See farms seeking capital",
    href: "/land/?kind=partnership",
    tint: "bg-[#EDE6F7] dark:bg-[#2f2545]",
  },
  {
    title: "Landowners",
    body: "List farmland for sale or lease; buyers, tenants and investors reach you through FarmExc.",
    cta: "List or find land",
    href: "/land/",
    tint: "bg-[#F6E4DC] dark:bg-[#422a20]",
  },
] as const;

const INTEL = [
  ["Official prices", "FAO, WFP, World Bank, EU, USDA and Agmarknet series with stored history.", "/markets/official/"],
  ["Weather and crop risk", "Forecasts and drought, heat and frost risk for the regions that move each crop.", "/weather/"],
  ["No Harvest Wasted", "Surplus lots routed to processors, exporters and food banks, with transport priced.", "/rescue/"],
] as const;

const TRUST = [
  ["Escrow until delivery", "Money is released only when the goods arrive as agreed."],
  ["Verified sellers", "Farmers climb from phone sign-in to verified seller before they can sell."],
  ["Shipment passport", "Quality and origin records, time-stamped on Bitcoin, checkable by anyone."],
  ["Official data", "Every outside price shows its source, so nobody has to take our word for it."],
] as const;

export default function Home() {
  return (
    <InstrumentsProvider>
      <Ticker />

      <section aria-labelledby="hero" className="border-b border-line bg-raised">
        <div className="mx-auto flex max-w-page flex-col items-center gap-5 px-4 py-12 text-center md:py-16">
          <p className="text-sm font-semibold text-brand">FarmExc Exchange · farmers, buyers, traders, investors</p>
          <h1 id="hero" className="max-w-4xl text-4xl font-bold leading-[1.05] sm:text-5xl lg:text-6xl">
            The world&apos;s agricultural exchange.
          </h1>
          <p className="max-w-2xl text-lg text-muted">
            Spot and futures on grains, softs, livestock, farm inputs, water and freight. Cleared with margin, settled
            through warehouse receipts and escrow, with official prices and crop risk alongside.
          </p>
          <form
            action="/markets/"
            method="get"
            role="search"
            className="flex w-full max-w-2xl flex-col gap-2 rounded-2xl border border-line bg-surface p-2 shadow-[0_12px_40px_rgb(14_27_44/0.08)] sm:flex-row"
          >
            <label htmlFor="home-search" className="sr-only">
              Search contracts
            </label>
            <input
              id="home-search"
              name="q"
              type="search"
              placeholder="Search contracts: wheat, coffee, urea…"
              className="min-w-0 flex-1 rounded-xl bg-raised px-4 py-3 text-base text-fg placeholder:text-muted"
            />
            <button type="submit" className="rounded-xl bg-brand px-6 py-3 font-semibold text-brand-fg hover:opacity-90">
              Search
            </button>
          </form>
          <ul className="flex flex-wrap justify-center gap-2 text-sm">
            {QUICK.map(([label, href]) => (
              <li key={href}>
                <Link href={href} className="block rounded-full border border-line bg-surface px-3 py-1.5 hover:border-fg/40">
                  {label}
                </Link>
              </li>
            ))}
          </ul>
        </div>
      </section>

      <div className="mx-auto max-w-page px-4">
        <section aria-labelledby="board" className="grid gap-4 py-10 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
          <div className="min-w-0 space-y-3">
            <MarketNotice />
            <QuoteBoard />
          </div>
          <div className="flex flex-col gap-4">
            <div className="rounded-2xl bg-ink p-5 text-ink-fg">
              <h2 className="text-lg font-bold">Trade like an exchange member</h2>
              <p className="mt-1 text-sm text-ink-muted">
                Pick a name and receive $1,000,000 in paper money. Orders are matched, margined, settled daily and
                delivered through receipts and escrow.
              </p>
              <div className="mt-4 flex flex-wrap gap-2">
                <Link href="/start/" className="rounded-lg bg-brand px-4 py-2 text-sm font-semibold text-brand-fg hover:opacity-90">
                  Open a paper account
                </Link>
                <Link
                  href="/markets/"
                  className="rounded-lg border border-ink-fg/30 px-4 py-2 text-sm font-semibold hover:bg-ink-fg/10"
                >
                  Browse contracts
                </Link>
              </div>
            </div>
            <div className="rounded-2xl border border-line bg-surface p-5">
              <h2 className="text-lg font-bold">Real trading is coming</h2>
              <p className="mt-1 text-sm text-muted">
                Leave your email and we will tell you once, when FarmExc opens for real. Farmers join free for their
                first year.
              </p>
              <Link
                href="/join/"
                className="mt-4 inline-block rounded-lg border border-line px-4 py-2 text-sm font-semibold hover:bg-raised"
              >
                Join the launch list
              </Link>
            </div>
          </div>
        </section>

        <section aria-labelledby="today" className="space-y-4 pb-12">
          <div className="flex flex-wrap items-baseline justify-between gap-2">
            <h2 id="today" className="text-2xl font-bold">
              Today&apos;s moves
            </h2>
            <span className="text-sm text-muted">Every product, coloured by its change since settlement</span>
          </div>
          <Heatmap />
        </section>

        <section aria-labelledby="roles" className="pb-12">
          <h2 id="roles" className="text-3xl font-bold">
            Start where you are
          </h2>
          <ul className="mt-5 grid gap-4 sm:grid-cols-2 lg:grid-cols-5">
            {ROLES.map((r) => (
              <li key={r.title}>
                <Link
                  href={r.href}
                  className="flex h-full flex-col gap-2 rounded-2xl border border-line bg-surface p-5 hover:border-fg/40"
                >
                  <span aria-hidden="true" className={`h-10 w-10 rounded-xl ${r.tint}`} />
                  <span className="text-lg font-semibold">{r.title}</span>
                  <span className="text-sm text-muted">{r.body}</span>
                  <span className="mt-auto pt-1 text-sm font-semibold text-brand">
                    {r.cta} <span aria-hidden="true">→</span>
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        </section>

        <section aria-labelledby="intel" className="pb-14">
          <p className="text-sm font-semibold text-brand">Market intelligence</p>
          <h2 id="intel" className="mt-1 max-w-2xl text-3xl font-bold">
            Every crop&apos;s price, risk and buyers, in one place.
          </h2>
          <ul className="mt-5 grid gap-4 md:grid-cols-3">
            {INTEL.map(([title, body, href]) => (
              <li key={href}>
                <Link href={href} className="flex h-full flex-col gap-1 rounded-2xl bg-raised p-5 hover:ring-1 hover:ring-line">
                  <span className="font-semibold">{title}</span>
                  <span className="text-sm text-muted">{body}</span>
                </Link>
              </li>
            ))}
          </ul>
        </section>
      </div>

      <section aria-labelledby="trust" className="bg-ink text-ink-fg">
        <div className="mx-auto max-w-page px-4 py-12 md:py-14">
          <h2 id="trust" className="max-w-2xl text-3xl font-bold">
            Every trade protected, every claim provable
          </h2>
          <ul className="mt-6 grid gap-6 sm:grid-cols-2 lg:grid-cols-4">
            {TRUST.map(([title, body]) => (
              <li key={title}>
                <p className="font-semibold">{title}</p>
                <p className="mt-1 text-sm text-ink-muted">{body}</p>
              </li>
            ))}
          </ul>
          <div className="mt-8 flex flex-wrap gap-x-6 gap-y-2 text-sm">
            <Link href="/verify/" className="underline underline-offset-2 hover:no-underline">
              Check a shipment passport
            </Link>
            <Link href="/simulation/" className="underline underline-offset-2 hover:no-underline">
              How the simulation works
            </Link>
          </div>
        </div>
      </section>
    </InstrumentsProvider>
  );
}
