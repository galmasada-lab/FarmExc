"use client";

import { useEffect, useMemo, useState } from "react";
import { getSettlements, SETTLEMENT_COLUMNS, settlementCells, settlementsCsv, type SettlementDay } from "@/lib/reports";

type State = { status: "loading" } | { status: "error"; message: string } | { status: "ok"; day: SettlementDay };

/** Daily settlement prices (BACKLOG G4): table, date picker, methodology and CSV download. */
export function Settlements() {
  const [date, setDate] = useState("");
  const [st, setSt] = useState<State>({ status: "loading" });

  useEffect(() => {
    const ac = new AbortController();
    setSt({ status: "loading" });
    getSettlements(date, ac.signal)
      .then((day) => setSt({ status: "ok", day }))
      .catch((e: unknown) => {
        if (!ac.signal.aborted) setSt({ status: "error", message: e instanceof Error ? e.message : "unavailable" });
      });
    return () => ac.abort();
  }, [date]);

  const day = st.status === "ok" ? st.day : undefined;
  const csvHref = useMemo(
    () => (day && day.rows.length ? `data:text/csv;charset=utf-8,${encodeURIComponent(settlementsCsv(day))}` : undefined),
    [day],
  );

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end gap-3">
        <label className="text-sm">
          <span className="block text-xs font-medium text-muted">Settlement date (UTC)</span>
          <select
            className="mt-1 rounded-md border border-line bg-surface px-2 py-1.5 text-sm"
            value={date || day?.date || ""}
            onChange={(e) => setDate(e.target.value)}
            data-testid="settlement-date"
            disabled={!day || day.dates.length === 0}
          >
            {day && day.dates.length === 0 && <option value="">No settlements yet</option>}
            {day?.dates.map((d) => (
              <option key={d} value={d}>
                {d}
              </option>
            ))}
          </select>
        </label>
        {csvHref && (
          <a
            href={csvHref}
            download={`farmexc-settlements-${day!.date}.csv`}
            className="rounded-md border border-line px-3 py-1.5 text-sm font-medium hover:bg-raised"
            data-testid="settlement-csv"
          >
            Download CSV
          </a>
        )}
      </div>

      <section className="overflow-x-auto rounded-xl border border-line bg-surface" aria-labelledby="stl-h" tabIndex={0}>
        <h2 id="stl-h" className="border-b border-line px-4 py-2.5 text-sm font-semibold">
          {day?.date ? `Settlement prices for ${day.date}` : "Settlement prices"}
        </h2>
        {st.status === "loading" ? (
          <p className="p-4 text-sm text-muted" aria-busy="true">
            Loading settlement prices…
          </p>
        ) : st.status === "error" ? (
          <p className="p-4 text-sm" role="status" data-testid="settlement-unavailable">
            Settlement prices are unavailable right now: {st.message}
          </p>
        ) : st.day.rows.length === 0 ? (
          <p className="p-4 text-sm text-muted" data-testid="settlement-empty">
            No settlement prices yet. They appear after the first daily close.
          </p>
        ) : (
          <table className="w-full text-sm" data-testid="settlement-table">
            <thead className="text-left text-xs text-muted">
              <tr>
                {SETTLEMENT_COLUMNS.map((c, i) => (
                  <th key={c} scope="col" className={`px-4 py-2 font-medium ${i === SETTLEMENT_COLUMNS.length - 1 ? "text-right" : ""}`}>
                    {c}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {st.day.rows.map((r) => {
                const cells = settlementCells(r);
                return (
                  <tr key={r.symbol} data-testid="settlement-row">
                    {cells.map((v, i) => (
                      <td
                        key={i}
                        className={`px-4 py-2 ${i === 0 ? "font-mono" : ""} ${i === cells.length - 1 ? "tabular text-right font-mono" : ""}`}
                      >
                        {v}
                      </td>
                    ))}
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
      </section>

      <section className="rounded-xl border border-line bg-surface p-4" aria-labelledby="meth-h" id="methodology">
        <h2 id="meth-h" className="text-sm font-semibold">
          Methodology
        </h2>
        <p className="mt-2 max-w-3xl text-sm text-muted" data-testid="settlement-methodology">
          {day?.methodology ||
            "At the daily close FarmExc settles every contract at its last traded price of the session; a contract that did not trade keeps its previous settlement price. Prices are simulated."}
        </p>
      </section>
    </div>
  );
}
