"use client";

import Link from "next/link";
import type { Account, Session } from "@/lib/api";
import { formatCents } from "@/lib/money";
import type { Loadable } from "./useTerminalData";

/** Paper-account figures shown above the terminal. */
export function AccountStrip({ session, account }: { session: Session | null; account: Loadable<Account> }) {
  if (!session) {
    return (
      <p className="rounded-xl border border-line bg-surface px-4 py-3 text-sm" data-testid="account-strip">
        You are viewing the market.{" "}
        <Link href="/start/" className="font-medium underline underline-offset-2 hover:no-underline">
          Open a paper account
        </Link>{" "}
        to place orders with simulated money.
      </p>
    );
  }
  const a = account.status === "loading" ? undefined : account.value;
  const figs: [string, number | undefined, boolean?][] = [
    ["Equity", a?.equityCents],
    ["Available", a?.availableCents],
    ["Initial margin", a?.initialMarginCents],
    ["Unrealised P&L", a?.unrealizedCents, true],
  ];
  return (
    <section aria-label="Paper account" className="rounded-xl border border-line bg-surface px-4 py-3" data-testid="account-strip">
      <div className="flex flex-wrap items-center gap-x-6 gap-y-2">
        <p className="w-full text-sm sm:w-auto">
          <span className="text-muted">Paper account </span>
          <span className="font-mono font-semibold">{session.account}</span>
        </p>
        <dl className="grid w-full grid-cols-2 gap-x-6 gap-y-2 sm:flex sm:w-auto sm:flex-1 sm:flex-wrap" aria-busy={!a && account.status === "loading"}>
          {figs.map(([k, v, signed]) => (
            <div key={k}>
              <dt className="text-xs text-muted">{k}</dt>
              <dd
                className={`tabular font-mono text-sm font-semibold ${
                  signed && v ? (v > 0 ? "text-up" : "text-down") : ""
                }`}
              >
                {v === undefined ? "…" : formatCents(v, { signed })}
              </dd>
            </div>
          ))}
        </dl>
      </div>
      {a?.marginCall && (
        <p role="alert" className="mt-2 rounded-md bg-down/15 px-3 py-2 text-sm font-semibold text-down" data-testid="margin-call">
          Margin call: equity is below the maintenance margin. New risk is refused; reduce positions or they will be
          closed automatically (paper money).
        </p>
      )}
      {account.status === "error" && (
        <p className="mt-2 text-sm" role="status">
          Account figures are unavailable: {account.message}
        </p>
      )}
    </section>
  );
}
