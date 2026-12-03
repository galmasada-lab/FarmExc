import Link from "next/link";
import { GROUPS, PRODUCTS, productsIn } from "@/lib/products";

export default function Home() {
  return (
    <div className="mx-auto max-w-page px-4">
      <section className="grid gap-10 py-12 md:py-20 lg:grid-cols-[1.1fr_1fr] lg:items-center">
        <div className="space-y-6">
          <p className="inline-flex items-center gap-2 rounded-full border border-line bg-surface px-3 py-1 text-xs font-medium text-muted">
            <span className="h-2 w-2 rounded-full bg-sim" aria-hidden="true" />
            Simulated market · paper money
          </p>
          <h1 className="text-4xl font-bold tracking-tight sm:text-5xl">
            One exchange for the world&apos;s farm commodities.
          </h1>
          <p className="max-w-xl text-lg text-muted">
            Trade spot and futures on grains, softs, livestock, farm inputs, water and freight. All contracts are in
            metric tonnes and US dollars, cleared with margin and settled through warehouse receipts and escrow.
          </p>
          <div className="flex flex-wrap gap-3">
            <Link
              href="/simulation/"
              className="rounded-md bg-brand px-5 py-2.5 text-sm font-semibold text-brand-fg hover:opacity-90"
            >
              How the simulation works
            </Link>
          </div>
        </div>
        <dl className="grid grid-cols-2 gap-3 sm:gap-4">
          {[
            [String(PRODUCTS.length), "products"],
            ["4", "market groups"],
            ["12", "months of futures listed"],
            ["$1,000,000", "paper money to start"],
          ].map(([value, label]) => (
            <div key={label} className="rounded-xl border border-line bg-surface p-4 sm:p-5">
              <dt className="text-xs uppercase tracking-wide text-muted">{label}</dt>
              <dd className="tabular mt-1 font-mono text-xl font-semibold min-[400px]:text-2xl sm:text-3xl">{value}</dd>
            </div>
          ))}
        </dl>
      </section>

      <section aria-labelledby="groups" className="space-y-6 pb-8">
        <h2 id="groups" className="text-2xl font-semibold tracking-tight">
          Markets
        </h2>
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
          {GROUPS.map((g) => (
            <article key={g.id} className="flex flex-col rounded-xl border border-line bg-surface p-5">
              <h3 className="font-semibold">{g.title}</h3>
              <p className="mt-1 text-sm text-muted">{g.blurb}</p>
              <ul className="mt-4 flex flex-wrap gap-1.5">
                {productsIn(g.id).map((p) => (
                  <li
                    key={p.code}
                    title={p.name}
                    className="rounded border border-line bg-raised px-1.5 py-0.5 font-mono text-xs text-fg"
                  >
                    FX-{p.code}
                  </li>
                ))}
              </ul>
            </article>
          ))}
        </div>
      </section>
    </div>
  );
}
