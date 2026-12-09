import { formatMinor, splitRows, totalsRows, type Split, type Totals } from "@/lib/fees";

/**
 * Gross, each side's platform fee, the payment/escrow provider's fee and the net for each side
 * of a deal, then what has been paid out so far. The same component serves buyers, farmers and
 * the operator, so every party sees the same numbers.
 */
export function SplitBreakdown({ split, totals, currency = "USD", testId = "split-breakdown" }: { split: Split; totals?: Totals; currency?: string; testId?: string }) {
  const rows = splitRows(split);
  const moved = totalsRows(totals);
  return (
    <dl className="mt-2 grid grid-cols-[1fr_auto] gap-x-4 gap-y-0.5 text-xs" data-testid={testId}>
      {rows.map((r) => (
        <Row key={r.key} id={r.key} label={r.label} note={r.note} value={formatMinor(r.minor, currency)} strong={r.strong} />
      ))}
      {moved.length > 0 && (
        <>
          <dt className="col-span-2 mt-1 border-t border-line pt-1 font-medium">So far</dt>
          {moved.map((r) => (
            <Row key={r.key} id={r.key} label={r.label} value={formatMinor(r.minor, currency)} strong={r.strong} />
          ))}
        </>
      )}
    </dl>
  );
}

function Row({ id, label, note, value, strong }: { id: string; label: string; note?: string; value: string; strong?: boolean }) {
  return (
    <>
      <dt className={strong ? "font-medium" : "text-muted"}>
        {label}
        {note && <span className="block text-[11px] text-muted">{note}</span>}
      </dt>
      <dd className={`tabular text-right font-mono ${strong ? "font-semibold" : ""}`} data-testid={`money-${id}`}>
        {value}
      </dd>
    </>
  );
}
