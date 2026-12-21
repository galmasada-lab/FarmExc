import type { Metadata } from "next";
import { ApiKeys } from "@/components/developers/ApiKeys";
import { ENDPOINTS } from "@/lib/openapi";

export const metadata: Metadata = {
  title: "API for buyers",
  description: "Connect your purchasing or trading system to FarmExc: offers and requests, bids, deals, documents, supplier profiles and prices, with read or trade API keys.",
};

const card = "rounded-xl border border-line bg-surface p-6";
const groups = [...new Set(ENDPOINTS.map((e) => e.group))];
const ACCESS = { public: "No key", read: "Read key", trade: "Trade key" } as const;

const EXAMPLE = `curl -H "Authorization: Bearer fxk_…" \\
  "https://www.farmexc.com/api/v1/board/listings?side=sell&fao=56&country=KE"`;

export default function DevelopersPage() {
  return (
    <div className="mx-auto max-w-page space-y-6 px-4 py-10 md:py-12">
      <div className="max-w-3xl">
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">API for buyers</h1>
        <p className="mt-3 text-muted">
          Connect your purchasing, ERP or trading system to FarmExc. Read offers for any product and country, post purchase requests, bid and counter,
          follow your deals and their documents, check a supplier, and pull exchange rates, farm-gate and official prices. Every reply is JSON marked
          &quot;mode&quot;:&quot;simulation&quot;: no goods or money move.
        </p>
      </div>

      <section className={card}>
        <h2 className="text-xl font-semibold">Your API keys</h2>
        <p className="mt-1 text-sm text-muted">
          A read key can only read; a trade key can also list, bid and accept for your account. Keep keys on your server, never in a web page or app. Revoke
          a key at once if it leaks. Keys cannot make other keys.
        </p>
        <div className="mt-4">
          <ApiKeys />
        </div>
      </section>

      <section className={card}>
        <h2 className="text-xl font-semibold">How to call it</h2>
        <pre className="mt-3 overflow-x-auto rounded-lg bg-raised p-3 font-mono text-xs" tabIndex={0} aria-label="Example request">{EXAMPLE}</pre>
        <ul className="mt-3 list-disc space-y-1 pl-5 text-sm">
          <li>Money is in integer minor units of the stated currency (cents for US dollars), quantities in whole kilograms, prices per tonne.</li>
          <li>Errors come back as {"{"}&quot;mode&quot;:&quot;simulation&quot;,&quot;error&quot;:&quot;…&quot;{"}"} with a normal HTTP status.</li>
          <li>Requests are rate-limited per address; on 429, wait for the Retry-After header.</li>
          <li>
            Machine-readable description (OpenAPI 3.1):{" "}
            <a href="/developers/openapi.json" className="font-semibold underline">
              /developers/openapi.json
            </a>
          </li>
        </ul>
      </section>

      {groups.map((g) => (
        <section key={g} className={card}>
          <h2 className="text-xl font-semibold">{g}</h2>
          <ul className="mt-3 divide-y divide-line text-sm">
            {ENDPOINTS.filter((e) => e.group === g).map((e) => (
              <li key={e.method + e.path} className="py-2 sm:grid sm:grid-cols-[minmax(0,22rem)_1fr_6rem] sm:gap-3">
                <code className="block break-all font-mono text-xs">
                  {e.method} {e.path}
                </code>
                <span className="block">{e.summary}</span>
                <span className="block text-xs text-muted sm:text-sm">{ACCESS[e.access]}</span>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  );
}
