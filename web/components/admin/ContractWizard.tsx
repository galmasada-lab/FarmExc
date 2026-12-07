"use client";

import { useEffect, useId, useState } from "react";
import { getContractSpec, listContract, type ContractSpec } from "@/lib/admin";
import { formatCents, formatPrice, onTick, parsePriceToCents } from "@/lib/money";
import { PRODUCTS } from "@/lib/products";
import { btnSm, card, field, primary } from "./ui";

const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

function monthName(ym: string): string {
  const [y, m] = ym.split("-");
  return `${MONTHS[Number(m) - 1]} ${y}`;
}

/**
 * Contract wizard: list a further futures month of a product (beyond the standing 12 months, up to
 * 36 months ahead, on the product's own month cycle and specification). Three steps: product,
 * month, opening price and confirmation.
 */
export function ContractWizard({ token }: { token: string }) {
  const ids = { product: useId(), month: useId(), price: useId(), err: useId() };
  const [product, setProduct] = useState("");
  const [spec, setSpec] = useState<ContractSpec | null>(null);
  const [symbol, setSymbol] = useState("");
  const [price, setPrice] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [reload, setReload] = useState(0);

  useEffect(() => {
    if (!product) return;
    let live = true;
    setSpec(null);
    getContractSpec(token, product)
      .then((s) => {
        if (!live) return;
        setSpec(s);
        setError(null);
      })
      .catch((e) => live && setError(e instanceof Error ? e.message : "The specification could not be loaded."));
    return () => {
      live = false;
    };
  }, [token, product, reload]);

  const month = spec?.listable.find((m) => m.symbol === symbol);
  const cents = parsePriceToCents(price);
  const priceProblem = !month
    ? null
    : cents === null || cents <= 0
      ? "Enter the opening price, e.g. 231.50."
      : !onTick(cents, spec!.tickCents)
        ? `Use the ${formatPrice(spec!.tickCents)} tick.`
        : cents * 2 < month.suggestedCents || cents > month.suggestedCents * 2
          ? "Stay within half and double the suggested price."
          : null;

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!month || priceProblem || cents === null) return setError(priceProblem ?? "Choose a month.");
    setBusy(true);
    setError(null);
    try {
      await listContract(token, month.symbol, cents);
      setNotice(`${month.symbol} is listed and open for trading at an opening price of ${formatPrice(cents)}.`);
      setSymbol("");
      setPrice("");
      setReload((r) => r + 1);
    } catch (err) {
      setError(err instanceof Error ? err.message : "The contract could not be listed.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <section aria-labelledby="cw-h" className={card} data-testid="contract-wizard">
      <div className="border-b border-line px-4 py-2.5">
        <h2 id="cw-h" className="text-sm font-semibold">
          List a contract month
        </h2>
      </div>
      {notice && (
        <p role="status" className="border-b border-line bg-raised px-4 py-2 text-sm" data-testid="cw-notice">
          {notice}
        </p>
      )}
      <form className="space-y-3 p-4" noValidate onSubmit={submit}>
        <div>
          <label htmlFor={ids.product} className="block text-xs text-muted">
            1. Product
          </label>
          <select
            id={ids.product}
            value={product}
            onChange={(e) => {
              setProduct(e.target.value);
              setSymbol("");
              setPrice("");
              setError(null);
            }}
            className={field}
          >
            <option value="">Choose a product…</option>
            {PRODUCTS.map((p) => (
              <option key={p.code} value={p.code}>
                {p.code} · {p.name}
              </option>
            ))}
          </select>
        </div>
        {product && !spec && !error && (
          <p className="text-sm text-muted" aria-busy="true">
            Loading the specification…
          </p>
        )}
        {spec && (
          <>
            <dl className="grid grid-cols-2 gap-x-4 gap-y-1 rounded-lg border border-line bg-raised p-3 text-xs sm:grid-cols-3" data-testid="cw-spec">
              {(
                [
                  ["Contract size", `${spec.size.toLocaleString("en-US")} ${spec.unit}`],
                  ["Tick", `${formatPrice(spec.tickCents)} = ${formatCents(spec.tickValueCents)}`],
                  ["Daily limit", `±${formatPrice(spec.limitCents)}`],
                  ["Matching", spec.match === "pro-rata" ? "Pro-rata" : "FIFO"],
                  ["Settlement", spec.settlement],
                  ["Listed now", `${spec.listed.length} contracts`],
                ] as const
              ).map(([k, v]) => (
                <div key={k} className="min-w-0">
                  <dt className="text-muted">{k}</dt>
                  <dd className="truncate font-medium" title={v}>
                    {v}
                  </dd>
                </div>
              ))}
            </dl>
            {spec.listable.length === 0 ? (
              <p className="text-sm" data-testid="cw-none">
                {spec.settlement.toLowerCase().includes("spot")
                  ? `${spec.name} trades spot only; there are no futures months to list.`
                  : `Every ${spec.name} month up to 36 months ahead is already listed.`}
              </p>
            ) : (
              <>
                <div>
                  <label htmlFor={ids.month} className="block text-xs text-muted">
                    2. Contract month (beyond the standing 12 months, up to 36 ahead)
                  </label>
                  <select
                    id={ids.month}
                    value={symbol}
                    onChange={(e) => {
                      setSymbol(e.target.value);
                      const m = spec.listable.find((x) => x.symbol === e.target.value);
                      setPrice(m ? (m.suggestedCents / 100).toFixed(2) : "");
                      setError(null);
                    }}
                    className={field}
                  >
                    <option value="">Choose a month…</option>
                    {spec.listable.map((m) => (
                      <option key={m.symbol} value={m.symbol}>
                        {monthName(m.month)} · {m.symbol}
                      </option>
                    ))}
                  </select>
                </div>
                {month && (
                  <>
                    <div>
                      <label htmlFor={ids.price} className="block text-xs text-muted">
                        3. Opening settlement price (US$ per {spec.unit})
                      </label>
                      <input
                        id={ids.price}
                        value={price}
                        inputMode="decimal"
                        onChange={(e) => setPrice(e.target.value)}
                        className={`${field} tabular font-mono`}
                        aria-invalid={priceProblem ? true : undefined}
                        aria-describedby={`${ids.price}-h${priceProblem || error ? ` ${ids.err}` : ""}`}
                      />
                      <p id={`${ids.price}-h`} className="mt-0.5 text-xs text-muted">
                        Suggested {formatPrice(month.suggestedCents)} (the furthest listed month&apos;s settlement). Last trading day{" "}
                        {month.lastTradingDay}.
                      </p>
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      <button type="submit" className={primary} disabled={busy || !!priceProblem}>
                        {busy ? "Listing…" : `List ${month.symbol}`}
                      </button>
                      <button
                        type="button"
                        className={btnSm}
                        onClick={() => {
                          setSymbol("");
                          setPrice("");
                        }}
                      >
                        Cancel
                      </button>
                    </div>
                  </>
                )}
              </>
            )}
          </>
        )}
        {(error || priceProblem) && (
          <p id={ids.err} role="alert" className="text-sm text-down">
            {error ?? priceProblem}
          </p>
        )}
      </form>
      <p className="border-t border-line px-4 py-2 text-xs text-muted">
        Listing is an engine command, recorded in the journal like every order; it cannot be undone, but a contract can be halted. New products need a
        specification in the rulebook first, so the wizard only lists further months of existing products.
      </p>
    </section>
  );
}
