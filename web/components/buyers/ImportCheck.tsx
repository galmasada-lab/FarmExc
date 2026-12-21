"use client";

import { useEffect, useId, useMemo, useState } from "react";
import { getRequirements, CATEGORY_LABELS, type Requirements } from "@/lib/buyerTrust";
import { COUNTRIES } from "@/lib/countries";
import { getFees } from "@/lib/data";
import { currencyOf, formatMoney, getFx, parseMoney, type FxRates } from "@/lib/fx";
import { INCOTERMS, INCOTERM_NAMES, landedCost, LandedCostError, tariffLinks, type Incoterm, type LandedResult } from "@/lib/landedCost";

const field = "w-full rounded-md border border-line bg-bg px-2 py-1.5 text-sm text-fg aria-[invalid=true]:border-down";
const card = "rounded-xl border border-line bg-surface";
const label = "block text-xs font-medium text-muted";

/** Percent typed as "0.3" or "12.5" → basis points; null if not a number with at most 2 decimals. */
export function pctToBps(s: string): number | null {
  const t = s.trim();
  if (t === "") return 0;
  if (!/^\d{1,3}(\.\d{1,2})?$/.test(t)) return null;
  const [w, f = ""] = t.split(".");
  return Number(w) * 100 + Number((f + "00").slice(0, 2));
}

/** Tonnes typed as "25" or "2.5" → kg. */
export function tonnesToKg(s: string): number | null {
  const t = s.trim().replace(/,/g, "");
  if (!/^\d{1,9}(\.\d{1,3})?$/.test(t)) return null;
  const [w, f = ""] = t.split(".");
  return Number(w) * 1000 + Number((f + "000").slice(0, 3));
}

type Form = {
  origin: string;
  destination: string;
  product: string;
  category: string;
  organic: boolean;
  incoterm: Incoterm;
  tonnes: string;
  price: string;
  priceCurrency: string;
  costCurrency: string;
  freight: string;
  exportCharges: string;
  insurance: string;
  duty: string;
  vat: string;
  destCharges: string;
  inland: string;
  buyerCurrency: string;
};

const START: Form = {
  origin: "BD",
  destination: "MY",
  product: "Potatoes",
  category: "",
  organic: false,
  incoterm: "FOB",
  tonnes: "25",
  price: "300",
  priceCurrency: "USD",
  costCurrency: "USD",
  freight: "1500",
  exportCharges: "",
  insurance: "0.3",
  duty: "0",
  vat: "0",
  destCharges: "400",
  inland: "250",
  buyerCurrency: "",
};

const COMMON = ["USD", "EUR", "GBP", "CNY", "INR", "BDT", "MYR", "IDR", "KES", "NGN", "EGP", "AED", "SAR", "TRY", "BRL", "MXN", "JPY", "ZAR"];

export function ImportCheck() {
  const id = useId();
  const [f, setF] = useState<Form>(START);
  const [fx, setFx] = useState<FxRates | null>(null);
  const [fxError, setFxError] = useState<string | null>(null);
  const [feeBps, setFeeBps] = useState(0);
  const [reqs, setReqs] = useState<Requirements | null>(null);
  const [reqError, setReqError] = useState<string | null>(null);

  useEffect(() => {
    getFx()
      .then(setFx)
      .catch((e) => setFxError(e instanceof Error ? e.message : "Exchange rates are unavailable."));
    getFees()
      .then((fees) => {
        const e = fees.escrow;
        if (e) setFeeBps(Math.round((e.platformFeeBps * e.platformFeeBuyerSharePct) / 100));
      })
      .catch(() => {});
  }, []);

  useEffect(() => {
    if (!f.origin || !f.destination) return;
    const t = setTimeout(() => {
      getRequirements({ origin: f.origin, destination: f.destination, product: f.product, category: f.category || undefined, organic: f.organic })
        .then((r) => {
          setReqs(r);
          setReqError(null);
        })
        .catch((e) => setReqError(e instanceof Error ? e.message : "The document rules could not be loaded."));
    }, 250);
    return () => clearTimeout(t);
  }, [f.origin, f.destination, f.product, f.category, f.organic]);

  const buyerCurrency = f.buyerCurrency || currencyOf(f.destination, fx);
  const currencies = useMemo(() => {
    const s = new Set([...COMMON, ...Object.keys(fx?.rates ?? {})]);
    return [...s].sort();
  }, [fx]);

  const { result, problem } = useMemo((): { result: LandedResult | null; problem: string | null } => {
    const kg = tonnesToKg(f.tonnes);
    const price = parseMoney(f.price, f.priceCurrency);
    if (!kg) return { result: null, problem: "Enter the quantity in tonnes." };
    if (price === null) return { result: null, problem: "Enter the seller's price per tonne." };
    const money = (s: string) => (s.trim() === "" ? 0 : parseMoney(s, f.costCurrency));
    const nums = { freight: money(f.freight), exportCharges: money(f.exportCharges), destCharges: money(f.destCharges), inland: money(f.inland) };
    if (Object.values(nums).some((v) => v === null)) return { result: null, problem: "Costs must be plain amounts, e.g. 1500 or 1,500.50." };
    const rates = { insurance: pctToBps(f.insurance), duty: pctToBps(f.duty), vat: pctToBps(f.vat) };
    if (Object.values(rates).some((v) => v === null)) return { result: null, problem: "Rates are percentages with up to two decimals, e.g. 0.3 or 12.5." };
    try {
      return {
        problem: null,
        result: landedCost(
          {
            incoterm: f.incoterm,
            destination: f.destination,
            quantityKg: kg,
            priceMinorPerTonne: price,
            priceCurrency: f.priceCurrency,
            costCurrency: f.costCurrency,
            freightMinor: nums.freight ?? 0,
            exportChargesMinor: nums.exportCharges ?? 0,
            destinationChargesMinor: nums.destCharges ?? 0,
            inlandMinor: nums.inland ?? 0,
            insuranceBps: rates.insurance ?? 0,
            dutyBps: rates.duty ?? 0,
            vatBps: rates.vat ?? 0,
            buyerFeeBps: feeBps,
            buyerCurrency,
          },
          fx,
        ),
      };
    } catch (e) {
      return { result: null, problem: e instanceof LandedCostError ? `Cannot work it out: ${e.message}.` : "Cannot work it out." };
    }
  }, [f, fx, feeBps, buyerCurrency]);

  const set = (k: keyof Form) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) =>
    setF((x) => ({ ...x, [k]: e.target.type === "checkbox" ? (e.target as HTMLInputElement).checked : e.target.value }));
  const country = (k: "origin" | "destination", text: string) => (
    <div>
      <label htmlFor={`${id}-${k}`} className={label}>
        {text}
      </label>
      <select id={`${id}-${k}`} value={f[k]} onChange={set(k)} className={`${field} mt-1`}>
        {COUNTRIES.map(([c, n]) => (
          <option key={c} value={c}>
            {n}
          </option>
        ))}
      </select>
    </div>
  );
  const money = (k: keyof Form, text: string, cur: string, hint?: string) => (
    <div>
      <label htmlFor={`${id}-${k}`} className={label}>
        {text} ({cur})
      </label>
      <input id={`${id}-${k}`} inputMode="decimal" value={f[k] as string} onChange={set(k)} className={`${field} mt-1 font-mono`} placeholder={hint} />
    </div>
  );
  const pct = (k: keyof Form, text: string) => (
    <div>
      <label htmlFor={`${id}-${k}`} className={label}>
        {text} (%)
      </label>
      <input id={`${id}-${k}`} inputMode="decimal" value={f[k] as string} onChange={set(k)} className={`${field} mt-1 font-mono`} />
    </div>
  );
  const pays = (term: Incoterm) => ({ freight: ["EXW", "FCA", "FAS", "FOB"].includes(term), exw: term === "EXW" });
  const fmt = (m: number) => formatMoney(m, buyerCurrency);

  return (
    <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]" data-testid="import-check">
      <form className={`${card} space-y-5 p-5`} onSubmit={(e) => e.preventDefault()} aria-label="Shipment">
        <fieldset className="grid gap-3 sm:grid-cols-2">
          <legend className="mb-2 text-sm font-semibold">The deal</legend>
          {country("origin", "From (origin)")}
          {country("destination", "To (your country)")}
          <div>
            <label htmlFor={`${id}-product`} className={label}>
              Product
            </label>
            <input id={`${id}-product`} value={f.product} onChange={set("product")} maxLength={80} className={`${field} mt-1`} />
          </div>
          <div>
            <label htmlFor={`${id}-category`} className={label}>
              Kind of product
            </label>
            <select id={`${id}-category`} value={f.category} onChange={set("category")} className={`${field} mt-1`}>
              <option value="">From the product name{reqs ? ` (${CATEGORY_LABELS[reqs.category] ?? reqs.category})` : ""}</option>
              {Object.entries(CATEGORY_LABELS).map(([k, v]) => (
                <option key={k} value={k}>
                  {v}
                </option>
              ))}
            </select>
          </div>
          <div>
            <label htmlFor={`${id}-incoterm`} className={label}>
              Delivery term (Incoterm)
            </label>
            <select id={`${id}-incoterm`} value={f.incoterm} onChange={set("incoterm")} className={`${field} mt-1`}>
              {INCOTERMS.map((t) => (
                <option key={t} value={t}>
                  {t}: {INCOTERM_NAMES[t]}
                </option>
              ))}
            </select>
          </div>
          <div className="flex items-end gap-2 pb-1.5">
            <input id={`${id}-organic`} type="checkbox" checked={f.organic} onChange={set("organic")} className="h-4 w-4" />
            <label htmlFor={`${id}-organic`} className="text-sm">
              Sold as organic
            </label>
          </div>
          <div>
            <label htmlFor={`${id}-tonnes`} className={label}>
              Quantity (tonnes)
            </label>
            <input id={`${id}-tonnes`} inputMode="decimal" value={f.tonnes} onChange={set("tonnes")} className={`${field} mt-1 font-mono`} />
          </div>
          <div className="grid grid-cols-[1fr_auto] gap-2">
            <div>
              <label htmlFor={`${id}-price`} className={label}>
                Seller&apos;s price per tonne
              </label>
              <input id={`${id}-price`} inputMode="decimal" value={f.price} onChange={set("price")} className={`${field} mt-1 font-mono`} />
            </div>
            <div>
              <label htmlFor={`${id}-pcur`} className={label}>
                Currency
              </label>
              <select id={`${id}-pcur`} value={f.priceCurrency} onChange={set("priceCurrency")} className={`${field} mt-1`}>
                {currencies.map((c) => (
                  <option key={c}>{c}</option>
                ))}
              </select>
            </div>
          </div>
        </fieldset>
        <fieldset className="grid gap-3 sm:grid-cols-2">
          <legend className="mb-2 text-sm font-semibold">Your costs on top</legend>
          <div>
            <label htmlFor={`${id}-ccur`} className={label}>
              Currency of the quotes below
            </label>
            <select id={`${id}-ccur`} value={f.costCurrency} onChange={set("costCurrency")} className={`${field} mt-1`}>
              {currencies.map((c) => (
                <option key={c}>{c}</option>
              ))}
            </select>
          </div>
          <div>
            <label htmlFor={`${id}-bcur`} className={label}>
              Show the result in
            </label>
            <select id={`${id}-bcur`} value={buyerCurrency} onChange={set("buyerCurrency")} className={`${field} mt-1`}>
              {currencies.map((c) => (
                <option key={c}>{c}</option>
              ))}
            </select>
          </div>
          {pays(f.incoterm).exw && money("exportCharges", "Export loading and clearance", f.costCurrency)}
          {pays(f.incoterm).freight && money("freight", "International freight, whole shipment", f.costCurrency, "carrier or forwarder quote")}
          {pct("insurance", "Cargo insurance rate")}
          {pct("duty", "Import duty rate")}
          {pct("vat", "Import VAT or GST rate")}
          {money("destCharges", "Port, clearance and inspection", f.costCurrency)}
          {money("inland", "Delivery to your door", f.costCurrency)}
        </fieldset>
        <p className="text-xs text-muted">
          Import duty for your product:{" "}
          {tariffLinks(f.destination).map((l, i) => (
            <span key={l.href}>
              {i > 0 && " · "}
              <a href={l.href} target="_blank" rel="noopener noreferrer" className="underline underline-offset-2 hover:no-underline">
                {l.label}
              </a>
            </span>
          ))}
        </p>
      </form>

      <div className="space-y-6">
        <section className={`${card} p-5`} aria-labelledby={`${id}-lc`} data-testid="landed-cost">
          <h2 id={`${id}-lc`} className="text-lg font-semibold">
            Landed cost
          </h2>
          {fxError && <p className="mt-2 text-sm text-down">Exchange rates are unavailable ({fxError}); only same-currency sums work.</p>}
          {problem && (
            <p className="mt-3 text-sm text-down" role="status">
              {problem}
            </p>
          )}
          {result && (
            <>
              <p className="mt-3 font-mono text-3xl font-semibold" data-testid="landed-per-tonne">
                {fmt(result.perTonneMinor)} <span className="text-base font-normal text-muted">per tonne delivered</span>
              </p>
              <table className="mt-4 w-full text-sm">
                <caption className="sr-only">Landed cost by item</caption>
                <tbody>
                  {result.lines.map((l) => (
                    <tr key={l.key} className="border-t border-line">
                      <th scope="row" className="py-1.5 pr-2 text-left font-normal">
                        {l.label}
                        {l.note && <span className="block text-xs text-muted">{l.note}</span>}
                      </th>
                      <td className="py-1.5 text-right font-mono">{fmt(l.minor)}</td>
                    </tr>
                  ))}
                  <tr className="border-t-2 border-line font-semibold">
                    <th scope="row" className="py-2 text-left">
                      Total for {f.tonnes} t
                    </th>
                    <td className="py-2 text-right font-mono" data-testid="landed-total">
                      {fmt(result.totalMinor)}
                    </td>
                  </tr>
                </tbody>
              </table>
              {result.included.length > 0 && <p className="mt-3 text-xs text-muted">Already in the {f.incoterm} price: {result.included.join(", ")}.</p>}
              {result.notes.map((n) => (
                <p key={n} className="mt-1 text-xs text-muted">
                  {n}
                </p>
              ))}
              {fx?.attributions?.length ? <p className="mt-2 text-xs text-muted">Exchange rates: {fx.attributions.join("; ")}.</p> : null}
            </>
          )}
        </section>

        <section className={`${card} p-5`} aria-labelledby={`${id}-docs`} data-testid="required-docs">
          <h2 id={`${id}-docs`} className="text-lg font-semibold">
            Documents the seller must hand over
          </h2>
          {reqError && <p className="mt-2 text-sm text-down">{reqError}</p>}
          {reqs && reqs.documents.length === 0 && (
            <p className="mt-2 text-sm text-muted">None by default for this lane. You can still ask for any document in the deal&apos;s terms.</p>
          )}
          {reqs && reqs.documents.length > 0 && (
            <ul className="mt-3 space-y-3">
              {reqs.documents.map((d) => (
                <li key={d.code} className="text-sm">
                  <span className="font-medium">{d.name}</span>
                  <span className="block text-xs text-muted">
                    {d.reason}. Issued by: {d.issuer}.
                  </span>
                </li>
              ))}
            </ul>
          )}
          {reqs && (
            <p className="mt-3 text-xs text-muted">
              On a FarmExc escrow these documents are release conditions: the seller is paid only after you accept each one. {reqs.note}
            </p>
          )}
        </section>
      </div>
    </div>
  );
}
