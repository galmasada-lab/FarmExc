"use client";

import { useEffect, useState } from "react";
import { countryName } from "@/lib/compliance";
import { formatKg } from "@/lib/rescue";
import { PASSPORT_CODE, PAYMENT_STATE, SHIPMENT_STATE, getPassport, passportUrl, type PassportView as View } from "@/lib/proof";
import { ProofChecks } from "./ProofChecks";
import { QrCode } from "./QrCode";

const card = "rounded-xl border border-line bg-surface p-4";
const pct = (bps: number) => `${(bps / 100).toFixed(bps % 100 ? 2 : 0)}%`;
const day = (ts: string) => ts.slice(0, 16).replace("T", " ") + " UTC";

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div>
      <dt className="text-xs text-muted">{label}</dt>
      <dd className="font-medium">{children}</dd>
    </div>
  );
}

/** The public shipment passport, read by the code in its QR. */
export function PassportPage() {
  const [code, setCode] = useState<string | null>(null);
  const [view, setView] = useState<View | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    const c = new URLSearchParams(window.location.search).get("code") ?? "";
    setCode(c);
    if (!PASSPORT_CODE.test(c)) {
      setError("This link has no valid passport code. Scan the QR code on the shipment papers again.");
      return;
    }
    getPassport(c)
      .then(setView)
      .catch((e: unknown) =>
        setError(e instanceof Error && "status" in e && e.status === 404 ? "No shipment has this passport code." : "The passport could not be loaded. Try again later."),
      );
  }, []);

  if (error) {
    return (
      <p className="text-sm" data-testid="passport-error">
        {error}
      </p>
    );
  }
  if (!view || code === null) {
    return (
      <p className="text-sm text-muted" aria-busy="true">
        Loading…
      </p>
    );
  }
  const p = view.passport;
  const url = typeof window === "undefined" ? passportUrl(code) : new URL(passportUrl(code), window.location.origin).toString();
  return (
    <div className="space-y-4" data-testid="passport">
      <section className={`${card} flex flex-wrap items-start justify-between gap-4`}>
        <div className="min-w-0 space-y-1">
          <h2 className="text-xl font-semibold">
            {formatKg(p.kg)} of {p.product}
            {p.variety ? ` (${p.variety})` : ""}, grade {p.grade}
          </h2>
          <p className="text-sm text-muted">
            Shipment <span className="font-mono">{p.shipmentId}</span> · {SHIPMENT_STATE[p.journey.state] ?? p.journey.state}
            {p.simulated ? " · simulated" : ""}
          </p>
          <p className="text-sm" data-testid="passport-payment">
            Payment: {PAYMENT_STATE[p.payment] ?? p.payment}
          </p>
        </div>
        <figure className="text-center">
          <QrCode text={url} label={`QR code linking to this passport`} />
          <figcaption className="mt-1 text-xs text-muted">Scan to open this passport</figcaption>
        </figure>
      </section>

      <section className={card} aria-labelledby="pp-origin">
        <h2 id="pp-origin" className="font-semibold">
          Origin
        </h2>
        <dl className="mt-2 grid gap-3 text-sm sm:grid-cols-3">
          <Field label="Place">
            {p.origin.place}, {countryName(p.origin.country)}
          </Field>
          {p.origin.port && <Field label="Nearest port">{p.origin.port}</Field>}
          {p.origin.harvestedOn && <Field label="Harvested">{p.origin.harvestedOn}</Field>}
          <Field label="Storage">{p.origin.storage === "cold" ? "Cold store" : "Ambient"}</Field>
          {p.origin.farmId && <Field label="Farm registration">{p.origin.farmId}</Field>}
          {p.origin.coopMember && <Field label="Grower">A member farmer of a co-operative</Field>}
          {p.origin.plotSha256 && (
            <Field label={`Field plot (${p.origin.plotPoints} point${p.origin.plotPoints === 1 ? "" : "s"}), fingerprint`}>
              <span className="break-all font-mono text-xs">{p.origin.plotSha256}</span>
            </Field>
          )}
        </dl>
        {!p.origin.farmId && !p.origin.plotSha256 && <p className="mt-2 text-xs text-muted">The seller did not register a farm or plot for this lot.</p>}
      </section>

      <section className={card} aria-labelledby="pp-journey">
        <h2 id="pp-journey" className="font-semibold">
          Journey
        </h2>
        <p className="mt-1 text-sm">
          {p.journey.carrier}
          {p.journey.route ? ` · ${p.journey.route}` : ""}
          {p.journey.days ? `, about ${p.journey.days} days` : ""}
          {p.journey.reefer ? " · refrigerated" : ""}
        </p>
        {p.journey.tempBreaches > 0 && (
          <p className="mt-1 text-sm font-semibold text-down">
            {p.journey.tempBreaches} temperature breach{p.journey.tempBreaches === 1 ? "" : "es"} on the way.
          </p>
        )}
        <ol className="mt-2 space-y-1 text-sm" data-testid="passport-timeline">
          {p.timeline.map((s, i) => (
            <li key={i}>
              <span className="font-mono text-xs text-muted">{day(s.ts)}</span> {SHIPMENT_STATE[s.state] ?? s.state}
              {s.note ? `: ${s.note}` : ""}
            </li>
          ))}
        </ol>
      </section>

      <section className={card} aria-labelledby="pp-customs">
        <h2 id="pp-customs" className="font-semibold">
          Customs
        </h2>
        {p.customs.length === 0 ? (
          <p className="mt-1 text-sm text-muted">No customs step recorded yet.</p>
        ) : (
          <ul className="mt-2 space-y-1 text-sm" data-testid="passport-customs">
            {p.customs.map((c, i) => (
              <li key={i}>
                <span className="font-mono text-xs text-muted">{day(c.ts)}</span> {c.direction === "export" ? "Export from" : "Import into"}{" "}
                {countryName(c.country)}: {c.status} (declaration <span className="font-mono">{c.ref}</span>){c.note ? `, ${c.note}` : ""}
              </li>
            ))}
          </ul>
        )}
      </section>

      <section className={card} aria-labelledby="pp-quality">
        <h2 id="pp-quality" className="font-semibold">
          Quality
        </h2>
        <p className="mt-1 text-sm">
          Agreed: grade {p.spec.grade || "any"}, at most {pct(p.spec.maxDefectBps)} out of spec.
        </p>
        {p.inspection ? (
          <p className={`mt-1 text-sm ${p.inspection.passed ? "" : "font-semibold text-down"}`} data-testid="passport-inspection">
            Arrival inspection: grade {p.inspection.grade}, {pct(p.inspection.defectBps)} out of spec,{" "}
            {p.inspection.passed ? "passed" : `failed (${p.inspection.reason})`}.
            {p.inspection.reportSha256 && (
              <span className="block text-xs text-muted">
                Report fingerprint <span className="break-all font-mono">{p.inspection.reportSha256}</span>
              </span>
            )}
          </p>
        ) : (
          <p className="mt-1 text-sm text-muted">The buyer inspects the goods on arrival.</p>
        )}
      </section>

      <section className={card} aria-labelledby="pp-proof">
        <h2 id="pp-proof" className="font-semibold">
          Proof in Bitcoin
        </h2>
        <p className="mt-1 text-xs text-muted">
          Fingerprint (SHA-256) of this passport: <span className="break-all font-mono">{view.digest}</span>
        </p>
        {!view.proof ? (
          <p className="mt-2 text-sm" data-testid="proof-none">
            Not anchored yet. FarmExc anchors new and changed passports about once an hour.
          </p>
        ) : (
          <div className="mt-2 space-y-2">
            {!view.current && (
              <p className="text-sm" data-testid="proof-older">
                The shipment has moved on since the last anchoring. The proof below is for the previous version; the next run anchors this one.
              </p>
            )}
            <ProofChecks proof={view.proof} body={view.current ? view.body : undefined} />
          </div>
        )}
      </section>
    </div>
  );
}
