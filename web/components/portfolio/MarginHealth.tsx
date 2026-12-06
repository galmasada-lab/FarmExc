"use client";

import type { Account } from "@/lib/api";
import { formatCents } from "@/lib/money";
import { HEALTH_TEXT, formatBp, marginHealth, type HealthLevel } from "@/lib/portfolio";

// Badge text stays in the foreground colour (contrast); the level's colour is the border and dot.
const BADGE: Record<HealthLevel, string> = {
  flat: "border-line",
  healthy: "border-up/60",
  watch: "border-sim",
  call: "border-down/70",
};

const BAR: Record<HealthLevel, string> = {
  flat: "bg-muted",
  healthy: "bg-up",
  watch: "bg-sim",
  call: "bg-down",
};

/** Equity, margin and the account's health at a glance. */
export function MarginHealth({ account }: { account: Account }) {
  const h = marginHealth(account);
  const text = HEALTH_TEXT[h.level];
  const used = h.usedBp === null ? 10000 : Math.min(10000, h.usedBp);
  const figs: [string, number, boolean?][] = [
    ["Equity", account.equityCents],
    ["Cash", account.cashCents],
    ["Unrealised P&L", account.unrealizedCents, true],
    ["Paid into escrow", account.settlementCents],
    ["Initial margin", account.initialMarginCents],
    ["Maintenance margin", account.maintenanceMarginCents],
    ["Spot purchase reserve", account.spotReserveCents],
    ["Available for new orders", account.availableCents],
  ];
  return (
    <section aria-labelledby="health-h" className="rounded-xl border border-line bg-surface" data-testid="margin-health">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line px-4 py-2.5">
        <h2 id="health-h" className="text-sm font-semibold">
          Margin health
        </h2>
        <span
          className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-semibold text-fg ${BADGE[h.level]}`}
        >
          <span aria-hidden="true" className={`h-2 w-2 rounded-full ${BAR[h.level]}`} />
          <span data-testid="health-level">{text.title}</span>
        </span>
      </div>
      <div className="space-y-4 p-4">
        <div>
          <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 text-sm">
            <span>
              Initial margin uses{" "}
              <span className="tabular font-mono font-semibold" data-testid="health-used">
                {h.usedBp === null ? "all" : formatBp(h.usedBp)}
              </span>{" "}
              of equity
            </span>
            <span className="text-muted">
              Buffer above maintenance:{" "}
              <span
                className={`tabular font-mono font-semibold ${h.bufferCents < 0 ? "text-down" : "text-fg"}`}
                data-testid="health-buffer"
              >
                {formatCents(h.bufferCents)}
              </span>
            </span>
          </div>
          <div
            className="mt-2 h-2.5 overflow-hidden rounded-full bg-raised"
            role="meter"
            aria-label="Share of equity used by initial margin"
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={Math.trunc(used / 100)}
            aria-valuetext={h.usedBp === null ? "No equity" : formatBp(h.usedBp)}
          >
            <div className={`h-full rounded-full ${BAR[h.level]}`} style={{ width: `${used / 100}%` }} />
          </div>
          <p className="mt-2 text-sm text-muted" data-testid="health-detail">
            {text.detail}
          </p>
        </div>
        <dl className="grid grid-cols-2 gap-x-6 gap-y-3 sm:grid-cols-4">
          {figs.map(([k, v, signed]) => (
            <div key={k}>
              <dt className="text-xs text-muted">{k}</dt>
              <dd className={`tabular font-mono text-sm font-semibold ${signed && v ? (v > 0 ? "text-up" : "text-down") : ""}`}>
                {formatCents(v, { signed })}
              </dd>
            </div>
          ))}
        </dl>
      </div>
    </section>
  );
}
