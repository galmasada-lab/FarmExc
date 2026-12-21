"use client";

import Link from "next/link";
import { useCallback, useEffect, useState } from "react";
import type { Session } from "@/lib/api";
import { createKey, listKeys, revokeKey, type ApiKey } from "@/lib/openapi";
import { loadSession } from "@/lib/session";
import { explain } from "@/components/farmer/FarmerJoin";

const field = "w-full rounded-md border border-line bg-bg px-3 py-2 text-sm text-fg";
const btn = "rounded-md bg-brand px-3 py-2 text-sm font-semibold text-white disabled:opacity-50";
const btn2 = "rounded-md border border-line px-3 py-1.5 text-sm font-semibold disabled:opacity-50";
const day = (ms?: number) => (ms ? new Date(ms).toISOString().slice(0, 10) : "never");

export function ApiKeys() {
  const [session, setSession] = useState<Session | null | undefined>(undefined);
  const [keys, setKeys] = useState<ApiKey[]>([]);
  const [name, setName] = useState("");
  const [scope, setScope] = useState<"read" | "trade">("read");
  const [fresh, setFresh] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => setSession(loadSession()), []);
  const reload = useCallback(() => {
    if (session) listKeys(session.token).then(setKeys, (e) => setError(explain(e)));
  }, [session]);
  useEffect(reload, [reload]);

  if (session === undefined) return null;
  if (!session)
    return (
      <p className="text-sm">
        <Link href="/start/" className="font-semibold underline">
          Open a free account or sign in
        </Link>{" "}
        to make API keys.
      </p>
    );

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    try {
      const k = await createKey(session.token, name, scope);
      setFresh(k.key);
      setName("");
      reload();
    } catch (err) {
      setError(explain(err));
    }
  };
  return (
    <div className="space-y-4" data-testid="api-keys">
      <form onSubmit={submit} className="grid gap-3 sm:grid-cols-[1fr_12rem_auto] sm:items-end">
        <label className="block text-sm">
          <span className="font-medium">Key name</span>
          <input className={field} required maxLength={60} value={name} onChange={(e) => setName(e.target.value)} placeholder="ERP purchasing" />
        </label>
        <label className="block text-sm">
          <span className="font-medium">Scope</span>
          <select className={field} value={scope} onChange={(e) => setScope(e.target.value as "read" | "trade")}>
            <option value="read">Read only</option>
            <option value="trade">Read and trade</option>
          </select>
        </label>
        <button type="submit" className={btn}>
          Make a key
        </button>
      </form>
      {error && (
        <p role="alert" className="text-sm text-down">
          {error}
        </p>
      )}
      {fresh && (
        <div role="status" className="rounded-lg border border-up/60 p-3 text-sm">
          <p className="font-semibold">Copy your key now. It is shown only once; FarmExc keeps only a fingerprint of it.</p>
          <code className="mt-2 block break-all font-mono text-xs" data-testid="new-key">
            {fresh}
          </code>
        </div>
      )}
      {keys.length > 0 && (
        <div className="overflow-x-auto" tabIndex={0} role="region" aria-label="Your API keys">
        <table className="w-full text-left text-sm">
          <thead>
            <tr className="text-xs text-muted">
              <th className="py-1 font-medium">Name</th>
              <th className="py-1 font-medium">Key</th>
              <th className="py-1 font-medium">Scope</th>
              <th className="py-1 font-medium">Last used</th>
              <th className="py-1 font-medium">
                <span className="sr-only">Action</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {keys.map((k) => (
              <tr key={k.id} className="border-t border-line">
                <td className="py-1.5">{k.name}</td>
                <td className="py-1.5 font-mono text-xs">{k.hint}</td>
                <td className="py-1.5">{k.scope === "trade" ? "Read and trade" : "Read only"}</td>
                <td className="py-1.5">{day(k.lastUsedMs)}</td>
                <td className="py-1.5">
                  {k.revokedMs ? (
                    `Revoked ${day(k.revokedMs)}`
                  ) : (
                    <button type="button" className={btn2} onClick={() => revokeKey(session.token, k.id).then(reload, (e) => setError(explain(e)))}>
                      Revoke
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        </div>
      )}
    </div>
  );
}
