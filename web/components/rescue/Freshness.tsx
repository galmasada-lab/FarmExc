"use client";

import { age, left, type Freshness } from "@/lib/rescue";
import { fill } from "@/lib/regionsI18n";
import { word } from "@/lib/rescueI18n";
import { useRescueWords } from "./lang";

const TONE: Record<Freshness["status"], string> = {
  live: "border-up text-up",
  urgent: "border-sim bg-sim text-sim-fg",
  expiring: "border-down font-semibold text-down",
  expired: "border-line text-muted line-through",
  stale: "border-dashed border-line text-muted",
};

/** Live & Freshness: status pill, age of the seller's last confirmation and time to expiry. */
export function FreshBadge({ f, compact = false }: { f: Freshness; compact?: boolean }) {
  const { w, dir, lang } = useRescueWords();
  const a = age(f.ageMinutes);
  const l = left(f.hoursLeft);
  return (
    <span dir={dir} lang={lang} className="inline-flex flex-wrap items-baseline gap-x-2 gap-y-0.5" data-testid="fresh-badge" data-status={f.status}>
      <span className={`rounded-full border px-2 py-0.5 text-xs ${TONE[f.status]}`}>{word(w, `st_${f.status}`)}</span>
      {!compact && (
        <span className="text-xs text-muted">
          {f.updatedMs > 0 && fill(w.updated, { t: fill(word(w, `u_${a.unit}`), { n: a.n }) })}
          {f.updatedMs > 0 && " · "}
          {f.status === "expired"
            ? w.windowOver
            : fill(w.expiresIn, {
                t: fill(word(w, `u_${l.unit}`), { n: l.n }),
              })}
        </span>
      )}
    </span>
  );
}
