"use client";

import { useState } from "react";
import type { Session } from "@/lib/api";
import { issuePassport, passportUrl } from "@/lib/proof";

const btn = "rounded-md border border-line px-2.5 py-1 text-xs font-medium hover:bg-raised disabled:opacity-60";

/** Opens the shipment's public passport, issuing its code the first time (farmer or buyer). */
export function PassportButton({ session, shipmentId }: { session: Session; shipmentId: string }) {
  const [href, setHref] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  if (href) {
    return (
      <p className="mt-2 text-xs">
        <a className="font-medium underline" href={href} data-testid="passport-link">
          Open the shipment passport
        </a>{" "}
        <span className="text-muted">(public page with a QR code for the paperwork; no prices or names)</span>
      </p>
    );
  }
  return (
    <p className="mt-2 text-xs">
      <button
        type="button"
        className={btn}
        disabled={busy}
        data-testid="passport-issue"
        onClick={async () => {
          setBusy(true);
          setError(null);
          try {
            const sp = await issuePassport(session.token, shipmentId);
            setHref(passportUrl(sp.code ?? ""));
          } catch (e) {
            setError(e instanceof Error ? e.message : "The passport could not be made.");
          } finally {
            setBusy(false);
          }
        }}
      >
        Shipment passport
      </button>
      {error && <span className="ml-2">{error}</span>}
    </p>
  );
}
