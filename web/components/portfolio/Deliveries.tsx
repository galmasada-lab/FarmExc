"use client";

import { useState } from "react";
import type { Escrow, Receipt } from "@/lib/api";
import { formatCents, formatPrice } from "@/lib/money";
import { DELIVERY_STEPS, STATE_LABEL, heldInEscrow, isActive, nextStep, roleOf, sortEscrows, stepIndex } from "@/lib/portfolio";
import type { Loadable } from "@/components/terminal/useTerminalData";
import { DeliveryActions } from "./DeliveryActions";
import { VerifiedBadge } from "@/components/VerifiedBadge";

function utc(ts: string): string {
  const d = new Date(ts);
  return Number.isNaN(d.getTime()) ? ts : `${d.toISOString().slice(0, 16).replace("T", " ")} UTC`;
}

function Tracker({ e }: { e: Escrow }) {
  const at = stepIndex(e);
  const off = e.state === "disputed" || e.state === "refunded";
  return (
    <ol className="mt-3 grid grid-cols-4 gap-1" aria-label="Delivery progress">
      {DELIVERY_STEPS.map((s, i) => {
        const done = i <= at;
        const current = i === at;
        return (
          <li key={s.state} className="min-w-0" aria-current={current ? "step" : undefined}>
            <div className={`h-1.5 rounded-full ${done ? (off ? "bg-down/70" : "bg-up") : "bg-raised"}`} />
            <p className={`mt-1 text-[11px] leading-tight sm:text-xs ${current ? "font-semibold text-fg" : "text-muted"}`}>
              {s.label}
              <span className="sr-only">{done ? " (done)" : " (to do)"}</span>
            </p>
          </li>
        );
      })}
    </ol>
  );
}

/** Spot deliveries (escrows) with their progress, and the warehouse receipts the account holds. */
export function Deliveries({
  account,
  escrows,
  receipts,
  nowMs,
  token,
  verified = {},
  onChanged,
}: {
  account: string;
  escrows: Loadable<Escrow[]>;
  receipts: Loadable<Receipt[]>;
  nowMs: number;
  token: string;
  verified?: Record<string, string>;
  onChanged: () => void;
}) {
  const [notice, setNotice] = useState<string | null>(null);
  const allReceipts = receipts.status === "loading" ? undefined : receipts.value;
  const list = escrows.status === "loading" ? undefined : escrows.value;
  const held = receipts.status === "loading" ? undefined : receipts.value?.filter((r) => r.status === "free" || r.status === "encumbered");
  const active = list?.filter(isActive).length ?? 0;
  return (
    <section aria-labelledby="dlv-h" className="rounded-xl border border-line bg-surface" data-testid="deliveries">
      <div className="flex flex-wrap items-baseline justify-between gap-2 border-b border-line px-4 py-2.5">
        <h2 id="dlv-h" className="text-sm font-semibold">
          Spot deliveries {list && list.length > 0 && <span className="font-normal text-muted">({active} active)</span>}
        </h2>
        {list && heldInEscrow(list, account) > 0 && (
          <span className="text-xs text-muted" data-testid="escrow-held">
            Your money in escrow:{" "}
            <span className="tabular font-mono font-semibold text-fg">{formatCents(heldInEscrow(list, account))}</span>
          </span>
        )}
      </div>
      <div className="p-4">
        {notice && (
          <p role="status" className="mb-3 rounded-md bg-up/10 px-3 py-2 text-sm" data-testid="delivery-notice">
            {notice}
          </p>
        )}
        {!list ? (
          escrows.status === "error" ? (
            <p className="text-sm">Deliveries are unavailable: {escrows.message}</p>
          ) : (
            <p className="text-sm text-muted" aria-busy="true">
              Loading deliveries…
            </p>
          )
        ) : !list.length ? (
          <p className="text-sm text-muted" data-testid="no-deliveries">
            No spot deliveries. Buying or selling a spot contract (for example FX-WHT-SPOT) opens one: the buyer&apos;s money is held in
            escrow until the seller delivers a warehouse receipt, the goods pass inspection and the buyer accepts them (T+2).
          </p>
        ) : (
          <ul className="space-y-3">
            {sortEscrows(list).map((e) => {
              const role = roleOf(e, account);
              return (
                <li key={e.id} className="rounded-lg border border-line p-3" data-testid="delivery">
                  <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1 text-sm">
                    <p>
                      <span className={`font-semibold ${role === "buyer" ? "text-up" : "text-down"}`}>
                        {role === "buyer" ? "Bought" : "Sold"}
                      </span>{" "}
                      <span className="tabular font-mono">{e.qty}</span> <span className="font-mono">{e.symbol}</span>{" "}
                      <span className="tabular font-mono">@ {formatPrice(e.priceCents)}</span>{" "}
                      <span className="text-muted">
                        · {e.units} units · {formatCents(e.notionalCents)}
                      </span>
                    </p>
                    <span
                      className={`rounded-full border px-2 py-0.5 text-xs font-medium ${
                        e.state === "disputed" || e.state === "refunded"
                          ? "border-down/60 text-down"
                          : e.state === "released"
                            ? "border-up/50 text-up"
                            : "border-line text-muted"
                      }`}
                      data-testid="delivery-state"
                    >
                      {STATE_LABEL[e.state] ?? e.state}
                    </span>
                  </div>
                  {role && <DeliveryMoney e={e} role={role} />}
                  <Tracker e={e} />
                  <p className="mt-2 text-sm" data-testid="delivery-next">
                    {nextStep(e, account, nowMs)}
                  </p>
                  <DeliveryActions
                    escrow={e}
                    account={account}
                    receipts={allReceipts}
                    token={token}
                    onDone={(m) => {
                      setNotice(m);
                      onChanged();
                    }}
                  />
                  <p className="mt-2 text-xs text-muted" data-testid="delivery-counterparty">
                    {role === "buyer" ? "Seller" : "Buyer"}{" "}
                    <span className="font-mono text-fg">{role === "buyer" ? e.seller : e.buyer}</span>
                    <VerifiedBadge type={verified[role === "buyer" ? e.seller : e.buyer]} />
                  </p>
                  <p className="mt-1 text-xs text-muted">
                    Delivery {e.id} · deadline {utc(e.deadline)}
                    {e.receiptId ? ` · receipt #${e.receiptId}` : ""}
                  </p>
                </li>
              );
            })}
          </ul>
        )}
        {held && held.length > 0 && (
          <div className="mt-4" data-testid="receipts">
            <h3 className="text-xs font-semibold uppercase tracking-wide text-muted">Your warehouse receipts</h3>
            <ul className="mt-2 divide-y divide-line text-sm">
              {held.map((r) => (
                <li key={r.id} className="flex flex-wrap justify-between gap-x-3 py-1.5" data-testid="receipt">
                  <span>
                    <span className="font-mono">#{r.id}</span> {r.product} · {r.grade} ·{" "}
                    <span className="tabular font-mono">{r.units}</span> units
                  </span>
                  <span className="text-muted">
                    {r.warehouse}, {r.location} · {r.status === "free" ? "available to deliver" : "pledged to a delivery"}
                  </span>
                </li>
              ))}
            </ul>
          </div>
        )}
      </div>
    </section>
  );
}

/**
 * The money of one spot delivery for this side: the goods amount held in escrow, the trading fee
 * this side paid when the trade executed, and the total cost (buyer) or net proceeds (seller).
 */
function DeliveryMoney({ e, role }: { e: Escrow; role: "buyer" | "seller" }) {
  const fee = role === "buyer" ? (e.buyerFeeCents ?? 0) : (e.sellerFeeCents ?? 0);
  const total = role === "buyer" ? e.notionalCents + fee : e.notionalCents - fee;
  return (
    <dl className="mt-2 grid grid-cols-[1fr_auto] gap-x-4 gap-y-0.5 text-xs" data-testid="delivery-money">
      <dt className="text-muted">Goods (gross, held in escrow)</dt>
      <dd className="tabular text-right font-mono">{formatCents(e.notionalCents)}</dd>
      <dt className="text-muted">
        Your trading fee
        <span className="block text-[11px]">charged when the trade executed; not refunded if the delivery is refunded</span>
      </dt>
      <dd className="tabular text-right font-mono" data-testid="delivery-fee">
        {formatCents(fee)}
      </dd>
      <dt className="font-medium">{role === "buyer" ? "Your total cost" : "You receive on release (net)"}</dt>
      <dd className="tabular text-right font-mono font-semibold" data-testid="delivery-net">
        {formatCents(total)}
      </dd>
    </dl>
  );
}
