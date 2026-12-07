"use client";

import { useEffect, useMemo, useState } from "react";
import { badgeText, getVerified } from "@/lib/reports";

/** "Verified (simulated) · <type>" for an account whose identity review was approved (BACKLOG G3). */
export function VerifiedBadge({ type }: { type?: string }) {
  if (!type) return null;
  return (
    <span
      className="ml-1 inline-flex items-center rounded-full border border-up/50 px-2 py-0.5 text-[11px] font-medium text-up"
      title="Identity review approved on the FarmExc simulation. Not a real-world verification."
      data-testid="verified-badge"
    >
      {badgeText(type)}
    </span>
  );
}

/** Looks up which of these accounts are verified. Unverified accounts are absent from the result. */
export function useVerified(token: string | undefined, accounts: string[]): Record<string, string> {
  const key = useMemo(() => [...new Set(accounts.filter(Boolean))].sort().join(","), [accounts]);
  const [v, setV] = useState<Record<string, string>>({});
  useEffect(() => {
    if (!token || !key) return;
    let live = true;
    getVerified(token, key.split(","))
      .then((m) => live && setV(m))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, [token, key]);
  return v;
}
