"use client";

import Link from "next/link";
import { useEffect, useId, useRef, useState } from "react";
import { getWeather, type WeatherReport } from "@/lib/agdata";
import {
  chat,
  CROP_FAO,
  getMe,
  kgLabel,
  monthLabel,
  RUNGS,
  type FarmerView,
} from "@/lib/farmer";
import { CATALOGUE } from "@/lib/catalogue";
import { defaultUnit } from "@/lib/units";
import { FarmGateCard } from "@/components/board/FarmGateCard";
import { SimpleViewToggle } from "@/components/SimpleViewToggle";
import {
  getOfficialPrices,
  hundredths,
  unitLabel,
  type OfficialSeries,
} from "@/lib/official";
import { explain } from "./FarmerJoin";

const field =
  "w-full rounded-md border border-line bg-bg px-3 py-2 text-base text-fg";

interface Line {
  who: "farmer" | "assistant";
  text: string;
}

/** The farmer's home: the ladder, free prices and weather, the assistant and their expected harvests. */
export function FarmerHome({
  token,
  initial,
  onSignOut,
}: {
  token: string;
  initial: FarmerView;
  onSignOut: () => void;
}) {
  const [view, setView] = useState(initial);
  const [prices, setPrices] = useState<OfficialSeries[] | null>(null);
  const [weather, setWeather] = useState<WeatherReport | null>(null);
  const [dataNote, setDataNote] = useState("");
  const [lines, setLines] = useState<Line[]>([]);
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const inputId = useId();
  const logRef = useRef<HTMLOListElement>(null);
  const { farmer, ladder, supply } = view;
  const mainCrop = farmer.crops[0] ?? "";
  const cropFao = CROP_FAO[mainCrop];
  const cropItem = cropFao
    ? CATALOGUE.find((i) => i.code === cropFao)
    : undefined;
  const sellHref = cropFao ? `/board/?fao=${cropFao}&sell=1` : "/board/?sell=1";

  useEffect(() => {
    if (!mainCrop) return;
    getOfficialPrices(mainCrop)
      .then((xs) => {
        const local = xs.filter((x) => x.country === farmer.country);
        setPrices((local.length ? local : xs).slice(0, 3));
      })
      .catch(() => setDataNote("Official prices are not reachable right now."));
  }, [mainCrop, farmer.country]);

  useEffect(() => {
    if (!farmer.lat || !farmer.lon) return;
    getWeather(farmer.lat, farmer.lon)
      .then(setWeather)
      .catch(() =>
        setDataNote("The weather service is not reachable right now."),
      );
  }, [farmer.lat, farmer.lon]);

  const send = async (msg: string) => {
    setBusy(true);
    setError("");
    if (msg) setLines((l) => [...l, { who: "farmer", text: msg }]);
    try {
      const r = await chat(token, msg);
      setLines((l) => [...l, { who: "assistant", text: r.text }]);
      setView(await getMe(token));
    } catch (e) {
      setError(explain(e));
    } finally {
      setBusy(false);
    }
  };

  // The assistant opens with its next question.
  useEffect(() => {
    if (ladder.next) void send("");
    // Only once, on opening.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    logRef.current?.lastElementChild?.scrollIntoView({ block: "nearest" });
  }, [lines]);

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    const t = text.trim();
    if (!t || busy) return;
    setText("");
    void send(t);
  };

  const signals = weather?.signals ?? [];
  const days = (weather?.forecast ?? []).slice(0, 3);

  return (
    <div className="grid gap-6" data-testid="farmer-home">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <Link
          href={sellHref}
          className="rounded-md bg-brand px-4 py-2 text-sm font-semibold text-brand-fg hover:opacity-90"
        >
          Sell my harvest
        </Link>
        <SimpleViewToggle defaultOn />
      </div>
      <section
        aria-labelledby="ladder-h"
        className="rounded-xl border border-line bg-surface p-5"
      >
        <div className="flex flex-wrap items-baseline justify-between gap-2">
          <h2 id="ladder-h" className="text-lg font-semibold">
            {farmer.name ? `${farmer.name}, ` : ""}you are on step {ladder.rung}{" "}
            of 3
          </h2>
          <span className="font-mono text-sm" data-testid="score">
            Score {ladder.score}/100
          </span>
        </div>
        <div
          className="mt-2 h-2 overflow-hidden rounded-full bg-raised"
          aria-hidden="true"
        >
          <div
            className="h-full bg-brand"
            style={{ width: `${ladder.score}%` }}
          />
        </div>
        <ol className="mt-4 grid gap-3 sm:grid-cols-3">
          {RUNGS.map((r) => {
            const done = ladder.rung >= r.rung;
            return (
              <li
                key={r.rung}
                className={`rounded-lg border p-3 ${done ? "border-brand" : "border-line"}`}
              >
                <p className="text-sm font-semibold">
                  {done ? "✓ " : ""}
                  {r.rung}. {r.title}
                </p>
                <p className="mt-1 text-xs text-muted">{r.gives}</p>
                <ul className="mt-2 space-y-0.5 text-xs">
                  {ladder.checks
                    .filter((c) => c.rung === r.rung)
                    .map((c) => (
                      <li key={c.id} className={c.done ? "" : "text-muted"}>
                        {c.done ? "✓" : "○"} {c.label}
                      </li>
                    ))}
                </ul>
              </li>
            );
          })}
        </ol>
        {ladder.canSell ? (
          <p className="mt-4 text-sm">
            You are a verified seller.{" "}
            <Link href={sellHref} className="underline underline-offset-2">
              Sell your harvest
            </Link>{" "}
            now or before harvest, or{" "}
            <Link href="/rescue/" className="underline underline-offset-2">
              rescue a surplus
            </Link>{" "}
            that must go fast.
          </p>
        ) : (
          ladder.nextHint && (
            <p className="mt-4 text-sm">Next: {ladder.nextHint}</p>
          )
        )}
        {ladder.next === "vouch" && (
          <p className="mt-2 text-sm">
            Your farmer code:{" "}
            <strong className="font-mono">{farmer.account}</strong>. Give it to
            your co-op or farmer organisation.
          </p>
        )}
      </section>

      <div className="grid gap-6 lg:grid-cols-2">
        <section
          aria-labelledby="free-h"
          className="rounded-xl border border-line bg-surface p-5"
        >
          <h2 id="free-h" className="text-lg font-semibold">
            Free for you today
          </h2>
          <h3 className="mt-3 text-sm font-semibold">Official prices</h3>
          {prices === null ? (
            <p className="text-sm text-muted">Loading…</p>
          ) : prices.length === 0 ? (
            <p className="text-sm text-muted">
              No official price for this crop yet. We add sources every week.
            </p>
          ) : (
            <ul className="mt-1 space-y-1 text-sm" data-testid="farmer-prices">
              {prices.map((p) => (
                <li
                  key={[p.source, p.country, p.market, p.item, p.unit].join(
                    "|",
                  )}
                >
                  {p.item}, {p.country}
                  {p.market ? ` ${p.market}` : ""}:{" "}
                  <span className="font-mono">
                    {hundredths(p.latest.value)}
                  </span>{" "}
                  {unitLabel(p)}{" "}
                  <span className="text-muted">({p.latest.period})</span>
                </li>
              ))}
            </ul>
          )}
          <p className="mt-1 text-xs">
            <Link
              href="/markets/official/"
              className="underline underline-offset-2"
            >
              All official prices
            </Link>
          </p>
          <h3 className="mt-4 text-sm font-semibold">Weather at your farm</h3>
          {!farmer.lat ? (
            <p className="text-sm text-muted">
              Share your location to get weather alerts.
            </p>
          ) : weather === null ? (
            <p className="text-sm text-muted">Loading…</p>
          ) : signals.length > 0 ? (
            <ul className="mt-1 space-y-1 text-sm" data-testid="farmer-alerts">
              {signals.slice(0, 3).map((s) => (
                <li
                  key={s.kind + (s.date ?? "")}
                  className={s.severity === "warning" ? "text-down" : ""}
                >
                  {s.detail}
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-sm">
              No frost, heat or heavy rain warnings.{" "}
              {days
                .map(
                  (d) =>
                    `${d.date.slice(5)}: ${d.tmaxDeciC != null ? Math.round(d.tmaxDeciC / 10) + "°" : ""}${d.rainDeciMm != null ? `, ${Math.round(d.rainDeciMm / 10)} mm` : ""}`,
                )
                .join(" · ")}
            </p>
          )}
          {dataNote && <p className="mt-2 text-xs text-muted">{dataNote}</p>}
        </section>

        <section
          aria-labelledby="chat-h"
          className="flex flex-col rounded-xl border border-line bg-surface p-5"
        >
          <h2 id="chat-h" className="text-lg font-semibold">
            Assistant
          </h2>
          <p className="text-xs text-muted">
            Answer in a few words, for example “20 t potatoes in March”. The
            same assistant works by SMS and WhatsApp at launch.
          </p>
          <ol
            ref={logRef}
            className="mt-3 max-h-72 min-h-24 space-y-2 overflow-y-auto text-sm"
            aria-live="polite"
            data-testid="chat-log"
          >
            {lines.map((l, i) => (
              <li
                key={i}
                className={
                  l.who === "farmer"
                    ? "ml-8 rounded-lg bg-raised px-3 py-2 text-right"
                    : "mr-8 whitespace-pre-line rounded-lg border border-line px-3 py-2"
                }
              >
                {l.text}
              </li>
            ))}
          </ol>
          <form onSubmit={submit} className="mt-3 flex gap-2">
            <label htmlFor={inputId} className="sr-only">
              Message to the assistant
            </label>
            <input
              id={inputId}
              value={text}
              onChange={(e) => setText(e.target.value)}
              maxLength={500}
              className={field}
              placeholder="Type here…"
            />
            <button
              type="submit"
              disabled={busy || !text.trim()}
              className="rounded-md bg-brand px-4 py-2 text-sm font-semibold text-brand-fg disabled:opacity-60"
            >
              Send
            </button>
          </form>
          {error && (
            <p role="alert" className="mt-2 text-sm text-down">
              {error}
            </p>
          )}
        </section>
      </div>

      {cropItem && farmer.country && (
        <FarmGateCard
          fao={cropItem.code}
          productName={cropItem.names.en}
          country={farmer.country}
          unit={defaultUnit(farmer.country, cropItem.group, cropItem.slug)}
        />
      )}

      <section
        aria-labelledby="supply-h"
        className="rounded-xl border border-line bg-surface p-5"
      >
        <h2 id="supply-h" className="text-lg font-semibold">
          Your expected harvests
        </h2>
        {supply.length === 0 ? (
          <p className="mt-1 text-sm text-muted">
            None yet. Tell the assistant what you expect to harvest, how much
            and when.
          </p>
        ) : (
          <table className="mt-2 w-full text-sm">
            <thead className="text-left text-muted">
              <tr>
                <th className="py-1 font-medium">Crop</th>
                <th className="py-1 font-medium">Quantity</th>
                <th className="py-1 font-medium">Harvest</th>
                <th className="py-1 font-medium">Storage</th>
                <th className="py-1 font-medium">
                  <span className="sr-only">Sell</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {supply.map((x) => (
                <tr
                  key={x.product + x.harvestMonth}
                  className="border-t border-line"
                >
                  <td className="py-1">{x.product.replace(/_/g, " ")}</td>
                  <td className="py-1 font-mono">{kgLabel(x.kg)}</td>
                  <td className="py-1">{monthLabel(x.harvestMonth)}</td>
                  <td className="py-1">{x.storage || "—"}</td>
                  <td className="py-1">
                    {CROP_FAO[x.product] && (
                      <Link
                        href={`/board/?fao=${CROP_FAO[x.product]}&sell=1`}
                        className="underline underline-offset-2"
                      >
                        Sell before harvest
                      </Link>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        <p className="mt-3 text-xs text-muted">
          Signed in as {farmer.phone}.{" "}
          <button
            type="button"
            onClick={onSignOut}
            className="underline underline-offset-2"
          >
            Sign out
          </button>
        </p>
      </section>
    </div>
  );
}
