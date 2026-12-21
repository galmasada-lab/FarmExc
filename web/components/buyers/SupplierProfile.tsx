"use client";

import { useEffect, useState } from "react";
import { ApiError } from "@/lib/api";
import { getSupplier, LIST_NAMES, trackRecord, type SupplierProfile as Profile } from "@/lib/buyerTrust";
import { countryName } from "@/lib/compliance";

const card = "rounded-xl border border-line bg-surface";

const TYPE: Record<string, string> = {
  farmer: "Farmer",
  cooperative: "Cooperative",
  trader: "Trader",
  institution: "Institution",
  broker: "Broker",
  landowner: "Landowner",
  investor: "Investor",
  input_supplier: "Input supplier",
};

const CERT: Record<string, string> = {
  organic_certificate: "Organic certificate",
  quality_certificate: "Quality certificate",
  certificate_of_analysis: "Laboratory analysis",
  halal_certificate: "Halal certificate",
};

const day = (ms?: number) => (ms ? new Date(ms).toISOString().slice(0, 10) : "");

function Stat({ label, value, hint }: { label: string; value: string | number; hint?: string }) {
  return (
    <div className="rounded-lg border border-line p-3">
      <p className="text-xs text-muted">{label}</p>
      <p className="font-mono text-xl font-semibold">{value}</p>
      {hint && <p className="text-xs text-muted">{hint}</p>}
    </div>
  );
}

export function SupplierProfile() {
  const [account, setAccount] = useState<string | null>(null);
  const [p, setP] = useState<Profile | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => setAccount(new URLSearchParams(window.location.search).get("account") ?? ""), []);
  useEffect(() => {
    if (!account) return;
    getSupplier(account)
      .then(setP)
      .catch((e) => setError(e instanceof ApiError && e.status === 404 ? "No supplier with this account, or the account is not public." : e instanceof Error ? e.message : "The profile could not be loaded."));
  }, [account]);

  const shell = (body: React.ReactNode) => (
    <div className="space-y-3">
      <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Supplier profile</h1>
      {body}
    </div>
  );
  if (account === null) return shell(null);
  if (!account) return shell(<p className="text-sm text-muted">Open a supplier from a deal or an offer to see their profile.</p>);
  if (error)
    return shell(
      <p role="alert" className="text-sm text-down">
        {error}
      </p>,
    );
  if (!p) return shell(<p className="text-sm text-muted">Loading the supplier…</p>);
  const title = p.name || `${p.verified ? "Verified " : ""}${(TYPE[p.accountType] ?? p.accountType).toLowerCase()} in ${countryName(p.country)}`;
  return (
    <div className="space-y-6" data-testid="supplier-profile">
      <section className={`${card} p-6`}>
        <h1 className="text-2xl font-bold tracking-tight sm:text-3xl">{title[0]!.toUpperCase() + title.slice(1)}</h1>
        <p className="mt-1 text-sm text-muted">
          {TYPE[p.accountType] ?? p.accountType} · {countryName(p.country)} · account {p.account}
          {p.memberSinceMs ? ` · on FarmExc since ${day(p.memberSinceMs)}` : ""}
        </p>
        <ul className="mt-4 flex flex-wrap gap-2 text-xs">
          <li className={`rounded-full border px-2.5 py-1 ${p.verified ? "border-up/60 text-up" : "border-line text-muted"}`}>
            {p.verified ? `Identity verified ${day(p.verifiedMs)}` : "Identity not verified yet"}
          </li>
          {p.screening?.clear && (
            <li className="rounded-full border border-up/60 px-2.5 py-1 text-up">
              Sanctions screened {day(p.screening.checkedMs)}: clear ({p.screening.lists.map((l) => LIST_NAMES[l] ?? l).join(", ")})
            </li>
          )}
          {p.farm && (
            <li className="rounded-full border border-line px-2.5 py-1">
              Farmer ladder: {p.farm.rung || "joined"}, confidence {p.farm.score}/100
            </li>
          )}
          {p.farm?.vouchedBy && <li className="rounded-full border border-line px-2.5 py-1">Vouched for by {p.farm.vouchedBy}</li>}
        </ul>
        <p className="mt-4 text-sm" data-testid="track-record">
          {trackRecord(p)}
        </p>
      </section>

      <section className={`${card} p-6`} aria-labelledby="sp-record">
        <h2 id="sp-record" className="text-lg font-semibold">
          Track record on FarmExc
        </h2>
        <div className="mt-4 grid grid-cols-2 gap-3 sm:grid-cols-4">
          <Stat label="Escrowed deals completed" value={p.deals.completed} hint={`${p.deals.total} in all, ${p.deals.open} open`} />
          <Stat label="Deals disputed" value={p.deals.disputed} hint={`${p.deals.refunded} refunded`} />
          <Stat label="Rescue sales paid out" value={p.rescue.released} hint={`${p.rescue.sales} sales, ${p.rescue.disputed} disputed`} />
          <Stat
            label="Documents right first time"
            value={p.documents.firstTimePct < 0 ? "–" : `${p.documents.firstTimePct}%`}
            hint={`${p.documents.accepted} accepted, ${p.documents.rejected} sent back`}
          />
        </div>
        {p.farm && (p.farm.crops?.length || p.farm.farmHaE1) ? (
          <p className="mt-4 text-sm text-muted">
            Grows {p.farm.crops?.join(", ") || "–"}
            {p.farm.farmHaE1 ? ` on ${(p.farm.farmHaE1 / 10).toLocaleString("en")} ha` : ""}
            {p.farm.village ? `, near ${p.farm.village}` : ""}.
          </p>
        ) : null}
      </section>

      <section className={`${card} p-6`} aria-labelledby="sp-certs">
        <h2 id="sp-certs" className="text-lg font-semibold">
          Certificates buyers accepted
        </h2>
        {p.certificates.length === 0 ? (
          <p className="mt-2 text-sm text-muted">None yet.</p>
        ) : (
          <ul className="mt-3 space-y-2 text-sm">
            {p.certificates.map((c, i) => (
              <li key={i}>
                <span className="font-medium">{CERT[c.type] ?? c.type}</span> from {c.issuer}, issued {c.issuedOn}, accepted {day(c.acceptedMs)}
              </li>
            ))}
          </ul>
        )}
      </section>
      <p className="text-xs text-muted">
        Built from FarmExc&apos;s own records: identity review, sanctions screening against the UN, EU and US lists, escrow outcomes and the
        documents buyers accepted. Prices and buyers&apos; names are never shown. A farmer&apos;s own name appears only if they chose to share it.
        {p.simulated ? " In simulation mode, deals are paper money." : ""}
      </p>
    </div>
  );
}
