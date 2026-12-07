"use client";

import { useCallback, useEffect, useState } from "react";
import type { Session } from "@/lib/api";
import { getAlerts, readAlerts, type Alert } from "@/lib/rescue-market";

const SHOWN = 5;

/** In-app alerts (R4): new matching lots, tenders, bids and awards. Other channels stay off. */
export function Alerts({ session, reloadKey }: { session: Session; reloadKey: number }) {
  const [list, setList] = useState<Alert[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const load = useCallback(async () => {
    try {
      setList(await getAlerts(session.token));
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Alerts are unavailable.");
    }
  }, [session.token]);
  useEffect(() => {
    void load();
  }, [load, reloadKey]);
  if (error) return null;
  if (!list || list.length === 0) return null;
  const unread = list.filter((a) => !a.read).length;
  return (
    <section aria-labelledby="al-h" className="rounded-xl border border-line bg-surface p-4" data-testid="rescue-alerts">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="al-h" className="text-sm font-semibold">
          Alerts {unread > 0 && <span className="rounded-full bg-brand px-2 py-0.5 text-xs text-brand-fg">{unread} new</span>}
        </h2>
        {unread > 0 && (
          <button
            type="button"
            className="rounded-md border border-line px-3 py-1.5 text-sm font-medium hover:bg-raised"
            onClick={async () => {
              await readAlerts(session.token).catch(() => {});
              await load();
            }}
          >
            Mark all read
          </button>
        )}
      </div>
      <ul className="mt-2 space-y-1 text-sm">
        {list.slice(0, SHOWN).map((a) => (
          <li key={a.id} className={a.read ? "text-muted" : ""} data-testid="alert">
            {a.text}
          </li>
        ))}
      </ul>
    </section>
  );
}
