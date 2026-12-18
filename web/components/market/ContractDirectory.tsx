"use client";

import Link from "next/link";
import { useEffect, useMemo, useState } from "react";
import type { Instrument } from "@/lib/api";
import { formatCents, formatPrice } from "@/lib/money";
import { getMarketsStatus, RULE, type BookState } from "@/lib/liquidity";
import { contractsOf, filterProducts, live, monthLabel, quoteOf, todayUTC } from "@/lib/market";
import { GROUPS, PRODUCTS, type Group, type Product } from "@/lib/products";
import { Change } from "./Change";
import { useMarket } from "./InstrumentsContext";

/** Tick value per contract in cents: tick (cents per unit) × units per contract. */
export function tickValueCents(p: Product): number {
  return p.tickCents * Number.parseInt(p.size, 10);
}

function summaryCounts(spot: number, futures: number): string {
  const parts = [spot ? "spot" : "", futures ? `${futures} futures month${futures === 1 ? "" : "s"}` : ""].filter(
    Boolean,
  );
  return parts.length ? ` (${parts.join(" + ")})` : "";
}

const unitLabel = (p: Product) => (p.unit === "t" ? "t" : p.unit);

function price(c: number | undefined) {
  return c === undefined ? "—" : formatPrice(c);
}

function ContractsTable({ product, list }: { product: Product; list: Instrument[] }) {
  if (!list.length) {
    return <p className="px-4 py-3 text-sm text-muted">No contracts loaded yet.</p>;
  }
  return (
    <div className="relative overflow-x-auto" tabIndex={0} role="region" aria-label={`FX-${product.code} contracts`}>
      <table className="w-full text-sm">
        <caption className="sr-only">
          Listed FX-{product.code} contracts, simulated prices in USD per {unitLabel(product)}
        </caption>
        <thead className="text-left text-xs uppercase tracking-wide text-muted">
          <tr className="border-b border-line">
            <th scope="col" className="px-4 py-2 font-medium">
              Contract
            </th>
            <th scope="col" className="px-2 py-2 text-right font-medium">
              Last
            </th>
            <th scope="col" className="px-2 py-2 text-right font-medium">
              Change
            </th>
            <th scope="col" className="hidden px-2 py-2 text-right font-medium sm:table-cell">
              Bid
            </th>
            <th scope="col" className="hidden px-2 py-2 text-right font-medium sm:table-cell">
              Ask
            </th>
            <th scope="col" className="hidden px-2 py-2 text-right font-medium md:table-cell">
              Settlement
            </th>
            <th scope="col" className="hidden px-4 py-2 text-right font-medium lg:table-cell">
              Last trading day
            </th>
          </tr>
        </thead>
        <tbody>
          {list.map((i) => {
            const q = quoteOf(i);
            return (
              <tr key={i.symbol} className="border-b border-line last:border-0">
                <th scope="row" className="px-4 py-2 text-left font-normal">
                  <Link
                    href={`/trade/?s=${i.symbol}`}
                    className="block font-mono font-semibold underline-offset-2 hover:underline"
                  >
                    {i.symbol}
                  </Link>
                  <span className="text-xs text-muted">
                    {monthLabel(i)}
                    {i.status === "halted" ? " · halted" : ""}
                  </span>
                </th>
                <td className="tabular px-2 py-2 text-right font-mono">{price(i.lastCents)}</td>
                <td className="px-2 py-2 text-right">
                  <Change bps={q.changeBps} className="text-xs" />
                </td>
                <td className="tabular hidden px-2 py-2 text-right font-mono sm:table-cell">{price(i.bidCents)}</td>
                <td className="tabular hidden px-2 py-2 text-right font-mono sm:table-cell">{price(i.askCents)}</td>
                <td className="tabular hidden px-2 py-2 text-right font-mono md:table-cell">
                  {price(i.settlementCents)}
                </td>
                <td className="tabular hidden px-4 py-2 text-right font-mono lg:table-cell">
                  {i.lastTradingDay ?? "T+2"}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

/** D11: a product's order book is shown as a live market only once enough real traders use it. */
function BookBadge({ state }: { state?: BookState }) {
  if (!state) return null;
  return state === "live" ? (
    <p className="mt-1 text-xs font-medium text-up" data-testid="book-state">
      Live market
    </p>
  ) : (
    <p className="mt-1 text-xs text-muted" data-testid="book-state">
      Order book building · opens with {RULE.openParticipants} active traders
    </p>
  );
}

function ProductCard({
  p,
  list,
  open,
  onToggle,
  book,
}: {
  p: Product;
  list: Instrument[];
  open: boolean;
  onToggle: (o: boolean) => void;
  book?: BookState;
}) {
  const mine = contractsOf(list, p.code);
  const futures = mine.filter((i) => i.month).length;
  const front = mine.find((i) => i.month) ?? mine[0];
  const frontQuote = front ? quoteOf(front) : undefined;
  const specs: [string, string][] = [
    ["Contract size", p.size],
    ["Tick", `${formatCents(p.tickCents)} per ${unitLabel(p)} (${formatCents(tickValueCents(p))} per contract)`],
    ["Daily limit", `±${formatCents(p.dailyLimitCents)} per ${unitLabel(p)}`],
    ["Matching", p.match === "FIFO" ? "Price-time (FIFO)" : "Pro-rata"],
    ["Settlement", p.settlement],
  ];
  return (
    <article
      id={p.code}
      className="scroll-mt-32 rounded-xl border border-line bg-surface"
      data-testid={`product-${p.code}`}
    >
      <div className="p-4 sm:p-5">
        <header className="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
          <div>
            <h2 className="flex flex-wrap items-baseline gap-x-3">
              <span className="font-mono text-lg font-semibold">FX-{p.code}</span>
              <span className="font-medium">{p.name}</span>
            </h2>
            <p className="text-xs text-muted">{GROUPS.find((g) => g.id === p.group)?.title}</p>
            <BookBadge state={book} />
          </div>
          {front && (
            <div className="sm:text-right" data-testid={`front-${p.code}`}>
              <p className="text-xs text-muted">
                {front.symbol} · {monthLabel(front)}
              </p>
              <p className="flex items-baseline gap-2 sm:justify-end">
                <span className="tabular font-mono font-semibold">
                  {frontQuote?.priceCents != null ? formatPrice(frontQuote.priceCents) : "—"}
                </span>
                <Change bps={frontQuote?.changeBps} className="text-xs" />
              </p>
            </div>
          )}
        </header>
        <dl className="mt-3 grid gap-x-6 gap-y-2 text-sm sm:grid-cols-2 lg:grid-cols-[auto_auto_auto_auto_1fr]">
          {specs.map(([k, v]) => (
            <div key={k}>
              <dt className="text-xs text-muted">{k}</dt>
              <dd>{v}</dd>
            </div>
          ))}
        </dl>
      </div>
      <details
        open={open}
        onToggle={(e) => onToggle((e.currentTarget as HTMLDetailsElement).open)}
        className="border-t border-line"
      >
        <summary className="cursor-pointer px-4 py-2.5 text-sm font-medium hover:bg-raised sm:px-5">
          Listed contracts{summaryCounts(mine.length - futures, futures)}
        </summary>
        <ContractsTable product={p} list={mine} />
      </details>
    </article>
  );
}

const FILTERS: { id: Group | "all"; title: string }[] = [
  { id: "all", title: "All" },
  ...GROUPS.map((g) => ({ id: g.id, title: g.title })),
];

/** Products with their specifications and every listed contract (simulated prices). */
export function ContractDirectory() {
  const m = useMarket();
  const [group, setGroup] = useState<Group | "all">("all");
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState<Record<string, boolean>>({});
  const list = useMemo(() => live(m.list, todayUTC()), [m.list]);
  const shown = filterProducts(group, query);
  const [books, setBooks] = useState<Record<string, BookState>>({});

  // Order-book state per product (D11). Without an answer no badge is shown.
  useEffect(() => {
    const ac = new AbortController();
    getMarketsStatus(ac.signal)
      .then((st) => setBooks(Object.fromEntries(st.map((b) => [b.product, b.state]))))
      .catch(() => {});
    return () => ac.abort();
  }, []);

  // /markets/?q=coffee (from the home page search) starts with that search.
  useEffect(() => {
    const q = new URLSearchParams(window.location.search).get("q");
    if (q) setQuery(q.slice(0, 60));
  }, []);

  // /markets/#WHT (from the heatmap) opens that product and scrolls to it.
  useEffect(() => {
    const go = () => {
      const code = decodeURIComponent(window.location.hash.slice(1)).toUpperCase();
      if (!/^[A-Z0-9]{3}$/.test(code)) return;
      setGroup("all");
      setQuery("");
      setOpen((o) => ({ ...o, [code]: true }));
      requestAnimationFrame(() => document.getElementById(code)?.scrollIntoView({ block: "start" }));
    };
    go();
    window.addEventListener("hashchange", go);
    return () => window.removeEventListener("hashchange", go);
  }, []);

  return (
    <div className="space-y-5" aria-busy={m.status === "loading"}>
      <div className="flex flex-col gap-3 lg:flex-row lg:items-end lg:justify-between">
        <div role="group" aria-label="Market group" className="flex flex-wrap gap-2">
          {FILTERS.map((f) => (
            <button
              key={f.id}
              type="button"
              aria-pressed={group === f.id}
              onClick={() => setGroup(f.id)}
              className={`rounded-full border px-3 py-1.5 text-sm font-medium ${
                group === f.id
                  ? "border-brand bg-brand text-brand-fg"
                  : "border-line bg-surface text-fg hover:bg-raised"
              }`}
            >
              {f.title}
            </button>
          ))}
        </div>
        <div className="lg:w-72">
          <label htmlFor="product-search" className="mb-1 block text-xs font-medium text-muted">
            Search products
          </label>
          <input
            id="product-search"
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="e.g. wheat or FX-KCA"
            autoComplete="off"
            className="w-full rounded-md border border-line bg-surface px-3 py-2 text-sm text-fg placeholder:text-muted"
          />
        </div>
      </div>
      <p className="text-sm text-muted" aria-live="polite" data-testid="directory-count">
        Showing {shown.length} of {PRODUCTS.length} products
      </p>
      {shown.length === 0 ? (
        <p className="rounded-xl border border-line bg-surface p-6 text-center text-muted">
          No product matches “{query}”.
        </p>
      ) : (
        <div className="space-y-4">
          {shown.map((p) => (
            <ProductCard
              key={p.code}
              p={p}
              list={list}
              open={!!open[p.code]}
              book={books[p.code]}
              onToggle={(o) => setOpen((s) => (s[p.code] === o ? s : { ...s, [p.code]: o }))}
            />
          ))}
        </div>
      )}
    </div>
  );
}
