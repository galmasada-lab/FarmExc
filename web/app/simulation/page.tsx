import type { Metadata } from "next";

export const metadata: Metadata = {
  title: "How the simulation works",
  description: "FarmExc runs in simulation mode: paper money, simulated prices and a labelled market-making bot.",
};

const POINTS: { title: string; body: string }[] = [
  {
    title: "Paper money only",
    body: "Each new account receives $1,000,000 in paper money once. It cannot be deposited, withdrawn or paid out, and it has no value outside FarmExc.",
  },
  {
    title: "Simulated prices",
    body: "Prices are made by orders on FarmExc itself, starting from simulated opening prices. They are not quotes from any real market and must not be used to value real goods or contracts.",
  },
  {
    title: "A labelled market maker",
    body: "To keep the order books busy, a simulated market maker places orders from accounts named mm-sim-…. Its orders are always marked as simulated.",
  },
  {
    title: "Real exchange mechanics",
    body: "Matching, margin, daily settlement, margin calls, liquidation, warehouse receipts and escrow all work the way a regulated exchange would run them, so you can learn the market without risking money.",
  },
  {
    title: "Why simulation",
    body: "Operating real futures, margin and clearing needs licences (for example from the CFTC in the US, under MiFID/EMIR in the EU, or from the Israel Securities Authority). Real-money trading stays switched off until FarmExc works with licensed partners.",
  },
];

export default function SimulationPage() {
  return (
    <div className="mx-auto max-w-3xl px-4 py-12">
      <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">How the simulation works</h1>
      <p className="mt-4 text-lg text-muted">
        FarmExc runs as a simulated market. Every page, price and API response is marked as simulated.
      </p>
      <ul className="mt-10 space-y-4">
        {POINTS.map((p) => (
          <li key={p.title} className="rounded-xl border border-line bg-surface p-5">
            <h2 className="font-semibold">{p.title}</h2>
            <p className="mt-1 text-muted">{p.body}</p>
          </li>
        ))}
      </ul>
    </div>
  );
}
