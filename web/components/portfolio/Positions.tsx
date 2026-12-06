"use client";

import Link from "next/link";
import type { Account, Instrument } from "@/lib/api";
import { formatCents, formatPrice } from "@/lib/money";
import { positionRows, positionTotals } from "@/lib/portfolio";

/** Open positions with mark, notional and unrealised P&L; each links to its trading screen. */
export function Positions({ account, instruments }: { account: Account; instruments: Instrument[] }) {
  const rows = positionRows(account.positions, instruments);
  const totals = positionTotals(rows);
  return (
    <section aria-labelledby="pos-h" className="rounded-xl border border-line bg-surface" data-testid="positions">
      <h2 id="pos-h" className="border-b border-line px-4 py-2.5 text-sm font-semibold">
        Positions {rows.length > 0 && <span className="font-normal text-muted">({rows.length})</span>}
      </h2>
      {!rows.length ? (
        <p className="p-4 text-sm text-muted" data-testid="no-positions">
          No open positions.{" "}
          <Link href="/trade/" className="text-fg underline underline-offset-2 hover:no-underline">
            Go to the trading screen
          </Link>
        </p>
      ) : (
        <>
          {/* Phones: one card per position, nothing hidden behind a sideways scroll. */}
          <ul className="divide-y divide-line sm:hidden" aria-label="Open positions">
            {rows.map((r) => (
              <li key={r.symbol} className="px-4 py-3" data-testid="position-card">
                <div className="flex items-baseline justify-between gap-3">
                  <Link href={`/trade/?s=${r.symbol}`} className="font-mono font-semibold underline-offset-2 hover:underline">
                    {r.symbol}
                  </Link>
                  <span className="tabular whitespace-nowrap font-mono text-sm">
                    <span className={r.qty > 0 ? "text-up" : "text-down"}>{r.side}</span> {Math.abs(r.qty)}
                  </span>
                </div>
                <p className="text-xs text-muted">
                  {r.name}
                  {r.spot ? " · spot" : ""} · {r.size} {r.unit} per contract
                </p>
                <dl className="mt-2 grid grid-cols-3 gap-2 text-sm">
                  <div>
                    <dt className="text-xs text-muted">Mark</dt>
                    <dd className="tabular font-mono">{formatPrice(r.markCents)}</dd>
                  </div>
                  <div>
                    <dt className="text-xs text-muted">Value</dt>
                    <dd className="tabular font-mono">{formatCents(r.notionalCents)}</dd>
                  </div>
                  <div className="text-right">
                    <dt className="text-xs text-muted">Unrealised P&amp;L</dt>
                    <dd className={`tabular font-mono ${r.unrealizedCents > 0 ? "text-up" : r.unrealizedCents < 0 ? "text-down" : ""}`}>
                      {formatCents(r.unrealizedCents, { signed: true })}
                    </dd>
                  </div>
                </dl>
              </li>
            ))}
            <li className="flex justify-between gap-3 px-4 py-2 text-xs text-muted">
              <span>
                Long {formatCents(totals.longCents)} · Short {formatCents(totals.shortCents)}
              </span>
              <span className="tabular font-mono font-semibold text-fg">{formatCents(totals.unrealizedCents, { signed: true })}</span>
            </li>
          </ul>
          <div className="hidden overflow-x-auto sm:block" tabIndex={0} role="region" aria-label="Positions table">
            <table className="w-full min-w-[36rem] text-sm">
              <caption className="sr-only">Open positions; amounts in US dollars of paper money</caption>
              <thead>
                <tr className="border-b border-line text-xs text-muted">
                  <th scope="col" className="px-4 py-2 text-left font-medium">
                    Contract
                  </th>
                  <th scope="col" className="px-2 py-2 text-right font-medium">
                    Position
                  </th>
                  <th scope="col" className="px-2 py-2 text-right font-medium">
                    Mark
                  </th>
                  <th scope="col" className="px-2 py-2 text-right font-medium">
                    Value
                  </th>
                  <th scope="col" className="whitespace-nowrap px-4 py-2 text-right font-medium">
                    Unrealised P&amp;L
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {rows.map((r) => (
                  <tr key={r.symbol} data-testid="position-row">
                    <th scope="row" className="px-4 py-2 text-left font-normal">
                      <Link href={`/trade/?s=${r.symbol}`} className="font-mono font-semibold underline-offset-2 hover:underline">
                        {r.symbol}
                      </Link>
                      <span className="block text-xs text-muted">
                        {r.name}
                        {r.spot ? " · spot" : ""} · {r.size} {r.unit} per contract
                      </span>
                    </th>
                    <td className="tabular whitespace-nowrap px-2 py-2 text-right font-mono">
                      <span className={r.qty > 0 ? "text-up" : "text-down"}>{r.side}</span> {Math.abs(r.qty)}
                    </td>
                    <td className="tabular whitespace-nowrap px-2 py-2 text-right font-mono">{formatPrice(r.markCents)}</td>
                    <td className="tabular whitespace-nowrap px-2 py-2 text-right font-mono">{formatCents(r.notionalCents)}</td>
                    <td
                      className={`tabular px-4 py-2 text-right font-mono ${r.unrealizedCents > 0 ? "text-up" : r.unrealizedCents < 0 ? "text-down" : ""}`}
                    >
                      {formatCents(r.unrealizedCents, { signed: true })}
                    </td>
                  </tr>
                ))}
              </tbody>
              <tfoot>
                <tr className="border-t border-line text-xs text-muted">
                  <th scope="row" className="px-4 py-2 text-left font-medium">
                    Total
                  </th>
                  <td className="px-2 py-2" colSpan={2} />
                  <td className="tabular whitespace-nowrap px-2 py-2 text-right font-mono" data-testid="positions-exposure">
                    <span className="block">Long {formatCents(totals.longCents)}</span>
                    <span className="block">Short {formatCents(totals.shortCents)}</span>
                  </td>
                  <td
                    className={`tabular px-4 py-2 text-right font-mono font-semibold ${totals.unrealizedCents > 0 ? "text-up" : totals.unrealizedCents < 0 ? "text-down" : "text-fg"}`}
                    data-testid="positions-pnl"
                  >
                    {formatCents(totals.unrealizedCents, { signed: true })}
                  </td>
                </tr>
              </tfoot>
            </table>
          </div>
        </>
      )}
      <p className="border-t border-line px-4 py-2 text-xs text-muted">
        Mark is the last simulated trade, or the settlement price if the contract has not traded. Futures P&amp;L is settled into cash at
        each daily close (21:00 UTC).
      </p>
    </section>
  );
}
