"use client";

import { useEffect, useId, useState } from "react";
import { clearOperator, getAllEscrows, loadOperator, parseOperatorToken, saveOperator, type Operator } from "@/lib/admin";
import { ApiError } from "@/lib/api";
import { DealEscrows } from "./DealEscrows";
import { DeliveryDesk } from "./DeliveryDesk";
import { IssueReceipt } from "./IssueReceipt";
import { KycReview } from "./KycReview";
import { Liquidity } from "./Liquidity";
import { MarketControls } from "./MarketControls";
import { MarketMaker } from "./MarketMaker";
import { RescueDisputes } from "./RescueDisputes";
import { Sanctions } from "./Sanctions";
import { ContractWizard } from "./ContractWizard";
import { Surveillance } from "./Surveillance";
import { Waitlist } from "./Waitlist";
import { btn, card, field, primary } from "./ui";

function utc(ms: number) {
  return `${new Date(ms).toISOString().slice(0, 16).replace("T", " ")} UTC`;
}

function SignIn({ onSignedIn }: { onSignedIn: (op: Operator) => void }) {
  const ids = { tok: useId(), err: useId(), help: useId() };
  const [raw, setRaw] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const op = parseOperatorToken(raw, Date.now());
    if ("problem" in op) return setError(op.problem);
    setBusy(true);
    setError(null);
    try {
      // The server checks the signature: an admin-only call proves the token works.
      await getAllEscrows(op.token, "disputed");
      saveOperator(op.token);
      onSignedIn(op);
    } catch (err) {
      setError(
        err instanceof ApiError && (err.status === 401 || err.status === 403)
          ? "The exchange did not accept this token (wrong server, or it was signed with another secret)."
          : err instanceof Error
            ? err.message
            : "The exchange could not be reached.",
      );
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className={`${card} max-w-2xl p-6`} data-testid="operator-signin">
      <h2 className="text-lg font-semibold">Operator sign-in</h2>
      <p id={ids.help} className="mt-2 text-sm text-muted">
        This desk is for the exchange operator. On the server, run <code className="rounded bg-raised px-1 font-mono text-fg">farmexc-admin-token</code>{" "}
        and paste the first line it prints. The token works for 12 hours and is kept only in this browser tab.
      </p>
      <form onSubmit={submit} noValidate className="mt-4 space-y-3">
        <div>
          <label htmlFor={ids.tok} className="block text-sm font-medium">
            Operator token
          </label>
          <textarea
            id={ids.tok}
            value={raw}
            onChange={(e) => setRaw(e.target.value)}
            rows={3}
            spellCheck={false}
            autoComplete="off"
            className={`${field} mt-1 break-all font-mono text-xs`}
            aria-invalid={error ? true : undefined}
            aria-describedby={error ? `${ids.err} ${ids.help}` : ids.help}
          />
        </div>
        <button type="submit" className={primary} disabled={busy}>
          {busy ? "Checking…" : "Open the operator desk"}
        </button>
        {error && (
          <p id={ids.err} role="alert" className="text-sm text-down">
            {error}
          </p>
        )}
      </form>
    </section>
  );
}

/** The exchange operator's desk: surveillance alerts, identity review, deliveries, receipts and market controls. */
export function Admin() {
  const [op, setOp] = useState<Operator | null>(null);
  const [checked, setChecked] = useState(false);
  const [reloadKey, setReloadKey] = useState(0);

  useEffect(() => {
    setOp(loadOperator(Date.now()));
    setChecked(true);
  }, []);

  return (
    <div className="mx-auto max-w-page space-y-4 px-4 py-6" aria-busy={!checked}>
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h1 className="text-2xl font-bold tracking-tight">Operator desk</h1>
        {op && (
          <p className="flex flex-wrap items-center gap-2 text-xs text-muted" data-testid="operator">
            <span>
              Signed in as <span className="font-mono font-semibold text-fg">{op.name}</span> · token valid until {utc(op.expiresMs)}
            </span>
            <button
              type="button"
              className={btn}
              onClick={() => {
                clearOperator();
                setOp(null);
              }}
            >
              Sign out
            </button>
          </p>
        )}
      </div>
      {checked && !op && <SignIn onSignedIn={setOp} />}
      {op && (
        <>
          <div className="grid gap-4 xl:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
            <div className="min-w-0 space-y-4">
              <Surveillance token={op.token} />
              <DeliveryDesk token={op.token} reloadKey={reloadKey} />
              <IssueReceipt token={op.token} onIssued={() => setReloadKey((k) => k + 1)} />
              <Waitlist token={op.token} />
            </div>
            <div className="min-w-0 space-y-4">
              <KycReview token={op.token} />
              <Sanctions token={op.token} />
              <MarketControls token={op.token} />
              <MarketMaker token={op.token} />
              <Liquidity token={op.token} />
              <RescueDisputes token={op.token} />
              <DealEscrows token={op.token} />
              <ContractWizard token={op.token} />
            </div>
          </div>
          <p className="text-xs text-muted" data-testid="admin-next">
            Every action on this desk works on paper money only.
          </p>
        </>
      )}
    </div>
  );
}
