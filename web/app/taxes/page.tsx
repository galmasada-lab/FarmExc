import type { Metadata } from "next";
import { COUNTRIES } from "@/lib/countries";
import { SOURCE_TAX, VAT_KINDS } from "@/lib/vat";
import data from "@/data/vat/countries.json";

export const metadata: Metadata = {
  title: "VAT on farm products by country",
  description:
    "The VAT, GST or sales tax each country charges on fresh produce, grain, meat, dairy, eggs and live animals, how farmers' own sales are treated, and how FarmExc puts official prices from every country on one basis: without VAT.",
};

interface Country {
  cc: string;
  tax: string;
  std: number | null;
  rates: Record<(typeof VAT_KINDS)[number], number>;
  farmer: string | null;
  farmerNote?: string | null;
  wholesaleNote?: string | null;
  retailIncl: boolean;
  informal?: string | null;
  exceptions?: string | null;
  sources?: string[] | null;
  checked: string;
  confidence: "high" | "medium" | "low";
}

const KIND_LABEL: Record<(typeof VAT_KINDS)[number], string> = {
  produce: "Fruit & veg",
  cereals: "Grain & bread",
  meat: "Meat & fish",
  dairy: "Dairy",
  eggs: "Eggs",
  live: "Live animals",
  otherFood: "Other food",
  nonFood: "Non-food",
};
const FARMER: Record<string, string> = {
  taxed: "charges VAT",
  exempt: "exempt",
  zero: "zero-rated",
  flat: "flat-rate scheme",
  threshold: "most below threshold",
  none: "no VAT",
};
const names = new Map(COUNTRIES.map(([c, n]) => [c, n]));
const rows = (data as Country[]).slice().sort((a, b) => (names.get(a.cc) ?? a.cc).localeCompare(names.get(b.cc) ?? b.cc));
const th = "px-2 py-1 text-start font-medium";
const td = "px-2 py-1";

export default function TaxesPage() {
  const low = rows.filter((r) => r.confidence === "low").length;
  return (
    <div className="mx-auto max-w-page space-y-8 px-4 py-10 md:py-12">
      <div className="max-w-3xl space-y-3">
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">VAT on farm products by country</h1>
        <p className="text-muted">
          Official prices come from {rows.length} countries, and each taxes food its own way. Most countries leave fresh, unprocessed farm
          produce out of VAT or tax it at a low rate, but not all: Chile, Denmark and Estonia charge the full rate on food, and Hungary charges
          27% on fruit and vegetables. To compare like with like, FarmExc shows every official price without VAT.
        </p>
      </div>

      <section className="max-w-3xl space-y-2 text-sm" aria-labelledby="how-h">
        <h2 id="how-h" className="text-xl font-semibold">
          How FarmExc handles it
        </h2>
        <ol className="list-decimal space-y-1 ps-5">
          <li>
            <strong>Farm gate.</strong> Farmers' own sales are usually outside VAT: exempt, below the registration threshold, or under a
            flat-rate farmers' scheme. Official farm-gate statistics (FAO, USDA, Statistics Canada, the EU) are quoted without VAT, so nothing
            is taken out.
          </li>
          <li>
            <strong>Wholesale.</strong> Sales between businesses carry VAT, but the buyer gets it back, so wholesale prices are normally
            quoted net. The exception we found: Chile's ODEPA publishes wholesale prices with 19% IVA in them, and FarmExc takes it out.
          </li>
          <li>
            <strong>Retail.</strong> Shelf prices hold the tax (except the US and Canada, where it is added at the till). FarmExc takes out
            the rate for that kind of product in that country, marks the result ≈ as an estimate, and shows the published price beside it.
          </li>
          <li>
            <strong>Deals on Buy &amp; sell</strong> are never adjusted: each offer and contract keeps its own currency, unit, delivery term,
            quality and tax. Each country's VAT is listed here so buyers know what they will pay on top.
          </li>
        </ol>
        <p className="text-muted">
          Checked {rows[0]?.checked}. {low} countries are marked * because their rules could not yet be confirmed from an official source dated
          2025 or later; treat those rates as a guide. Rates change: the table is reviewed when a country changes its law.
        </p>
      </section>

      <section className="space-y-2" aria-labelledby="rates-h">
        <h2 id="rates-h" className="text-xl font-semibold">
          Rates on a retail sale, %
        </h2>
        <div className="overflow-x-auto rounded-xl border border-line bg-surface">
          <table className="w-full text-sm" data-testid="vat-table">
            <thead className="text-muted">
              <tr>
                <th className={th} scope="col">
                  Country
                </th>
                <th className={th} scope="col">
                  Tax
                </th>
                <th className={`${th} text-end`} scope="col">
                  Standard
                </th>
                {VAT_KINDS.map((k) => (
                  <th key={k} className={`${th} text-end`} scope="col">
                    {KIND_LABEL[k]}
                  </th>
                ))}
                <th className={th} scope="col">
                  Farmer's own sale
                </th>
                <th className={th} scope="col">
                  Shelf prices
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.cc} id={r.cc} className="border-t border-line align-top">
                  <th scope="row" className={`${td} text-start font-normal`}>
                    <details>
                      <summary className="cursor-pointer">
                        {names.get(r.cc) ?? r.cc}
                        {r.confidence === "low" ? " *" : ""}
                      </summary>
                      <div className="mt-1 max-w-xl space-y-1 text-xs text-muted">
                        {r.farmerNote && <p>Farmers: {r.farmerNote}</p>}
                        {r.wholesaleNote && <p>Wholesale: {r.wholesaleNote}</p>}
                        {r.informal && <p>Markets: {r.informal}</p>}
                        {r.exceptions && <p>Exceptions: {r.exceptions}</p>}
                        <p>
                          Confidence: {r.confidence}. Sources:{" "}
                          {(r.sources ?? []).map((u, i) => (
                            <span key={u}>
                              {i > 0 ? ", " : ""}
                              <a href={u} className="underline" rel="nofollow noopener" target="_blank">
                                {new URL(u).hostname.replace(/^www\./, "")}
                              </a>
                            </span>
                          ))}
                        </p>
                      </div>
                    </details>
                  </th>
                  <td className={td}>{r.tax}</td>
                  <td className={`${td} text-end font-mono`}>{r.std ?? "–"}</td>
                  {VAT_KINDS.map((k) => (
                    <td key={k} className={`${td} text-end font-mono`}>
                      {r.rates[k]}
                    </td>
                  ))}
                  <td className={td}>{FARMER[r.farmer ?? ""] ?? r.farmer ?? "–"}</td>
                  <td className={td}>{r.retailIncl ? "include tax" : "tax added at till"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <section className="max-w-3xl space-y-2 text-sm" aria-labelledby="src-h">
        <h2 id="src-h" className="text-xl font-semibold">
          Official price sources and VAT
        </h2>
        <ul className="space-y-1">
          {Object.entries(SOURCE_TAX).map(([id, s]) => (
            <li key={id}>
              <span className="font-mono">{id}</span>: {s.tax === "included" ? "price includes the tax" : "price without VAT"} ({s.why})
            </li>
          ))}
        </ul>
      </section>
    </div>
  );
}
