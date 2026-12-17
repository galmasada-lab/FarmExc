"use client";

import { useEffect, useState } from "react";
import { otsBlobUrl, verify, verified, type Check, type Proof } from "@/lib/proof";

const Row = ({ ok, children }: { ok: boolean | undefined; children: React.ReactNode }) =>
  ok === undefined ? null : (
    <li className="flex gap-2">
      <span aria-hidden="true" className={ok ? "text-up" : "text-down"}>
        {ok ? "✓" : "✗"}
      </span>
      <span>
        <span className="sr-only">{ok ? "Passed: " : "Failed: "}</span>
        {children}
      </span>
    </li>
  );

const when = (ms: number) => new Date(ms).toISOString().slice(0, 16).replace("T", " ") + " UTC";

/** Re-checks a proof in the browser and explains how to check the Bitcoin part independently. */
export function ProofChecks({ proof, body }: { proof: Proof; body?: string }) {
  const [check, setCheck] = useState<Check | null>(null);
  const [href, setHref] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    void verify(proof, body).then((c) => live && setCheck(c));
    const u = otsBlobUrl(proof);
    setHref(u);
    return () => {
      live = false;
      URL.revokeObjectURL(u);
    };
  }, [proof, body]);
  const b = proof.batch;
  return (
    <div className="space-y-3 text-sm" data-testid="proof">
      {!check ? (
        <p className="text-muted" aria-busy="true">
          Checking…
        </p>
      ) : (
        <>
          <p className={`font-semibold ${verified(check) ? "text-up" : "text-down"}`} data-testid="proof-verdict">
            {verified(check) ? "The checks run in your browser passed." : "This proof does not check out."}
          </p>
          <ul className="space-y-1">
            <Row ok={check.body}>The document above hashes to the anchored fingerprint.</Row>
            <Row ok={check.leaf}>The fingerprint is entry “{proof.leaf.kind} {proof.leaf.ref}” of batch {b.id}.</Row>
            <Row ok={check.root}>
              Its path of {proof.path.length} hash{proof.path.length === 1 ? "" : "es"} leads to the batch root.
            </Row>
            <Row ok={check.ots}>The OpenTimestamps file is for that root.</Row>
          </ul>
        </>
      )}
      <p data-testid="proof-bitcoin">
        {b.status === "confirmed" ? (
          <>
            In Bitcoin: the root is in block <span className="font-mono">{b.bitcoinHeight}</span>
            {b.confirmedMs ? ` (seen ${when(b.confirmedMs)})` : ""}.
          </>
        ) : (
          <>
            Stamped {when(b.createdMs)}. Waiting for a Bitcoin block: the calendars put roots into Bitcoin within a few hours, and this page then shows
            the block.
          </>
        )}
      </p>
      <details className="rounded-md border border-line p-2">
        <summary className="cursor-pointer font-medium">Check it without FarmExc</summary>
        <ol className="mt-2 list-decimal space-y-1 pl-5 text-xs">
          <li>
            Download the proof file{" "}
            {href && (
              <a className="underline" href={href} download={`farmexc-anchor-${b.id}.ots`} data-testid="proof-ots">
                farmexc-anchor-{b.id}.ots
              </a>
            )}
            .
          </li>
          <li>
            Open opentimestamps.org, choose “Stamp &amp; Verify”, drop the file there and give it the root as the hash:{" "}
            <span className="break-all font-mono">{b.root}</span>. Or run <span className="font-mono">ots verify -d {b.root.slice(0, 8)}… file.ots</span>.
          </li>
          <li>
            The root is rebuilt from the fingerprint <span className="break-all font-mono">{proof.leaf.digest}</span> by hashing 0x00 followed by
            “kind|ref|fingerprint”, then each step of the path as 0x01 + left + right (SHA-256).
          </li>
        </ol>
      </details>
    </div>
  );
}
