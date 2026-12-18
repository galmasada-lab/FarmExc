"use client";

import { useCallback, useEffect, useId, useState } from "react";
import {
  deci,
  getFields,
  getWeather,
  hectares,
  mergedForecast,
  PLACES,
  rainShare,
  roundPosition,
  SIGNAL_LABEL,
  validCoord,
  type Fields,
  type WeatherReport,
} from "@/lib/agdata";

const btn = "rounded-md border border-line px-3 py-1.5 text-sm font-medium hover:bg-raised disabled:opacity-60";
const field = "w-full rounded-md border border-line bg-bg px-2 py-1.5 text-sm text-fg";
const card = "rounded-xl border border-line bg-surface p-4";

const weekday = (date: string) => new Date(`${date}T12:00:00Z`).toLocaleDateString("en-GB", { weekday: "short", day: "numeric", month: "short", timeZone: "UTC" });

/** Weather, crop risk and field mapping for one place (package agdata). */
export function WeatherDesk() {
  const id = useId();
  const [lat, setLat] = useState(PLACES[0]!.lat);
  const [lon, setLon] = useState(PLACES[0]!.lon);
  const [report, setReport] = useState<WeatherReport | null>(null);
  const [fields, setFields] = useState<Fields | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async (a: string, b: string) => {
    setBusy(true);
    setError(null);
    try {
      const [w, f] = await Promise.allSettled([getWeather(a, b), getFields(a, b)]);
      if (w.status === "fulfilled") setReport(w.value);
      else {
        setReport(null);
        setError(w.reason instanceof Error ? w.reason.message : "Weather is not available right now.");
      }
      setFields(f.status === "fulfilled" ? f.value : null);
    } finally {
      setBusy(false);
    }
  }, []);

  useEffect(() => {
    void load(PLACES[0]!.lat, PLACES[0]!.lon);
  }, [load]);

  const pick = (a: string, b: string) => {
    setLat(a);
    setLon(b);
    void load(a, b);
  };

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!validCoord(lat, lon)) {
      setError("Latitude must be -90 to 90 and longitude -180 to 180, with at most 4 decimals.");
      return;
    }
    void load(lat.trim(), lon.trim());
  };

  const here = () => {
    if (!navigator.geolocation) {
      setError("This browser cannot share its location. Type the coordinates instead.");
      return;
    }
    navigator.geolocation.getCurrentPosition(
      (p) => {
        const r = roundPosition(p.coords.latitude, p.coords.longitude);
        pick(r.lat, r.lon);
      },
      () => setError("Location was not shared. Pick a place or type the coordinates."),
      { maximumAge: 600_000, timeout: 10_000 },
    );
  };

  const days = report ? mergedForecast(report) : [];
  const share = report ? rainShare(report) : null;
  const signals = report?.signals ?? [];

  return (
    <div className="space-y-4">
      <section className={card} aria-labelledby={`${id}-where`}>
        <h2 id={`${id}-where`} className="text-lg font-semibold">
          Where is your farm?
        </h2>
        <div className="mt-3 flex flex-wrap gap-2" role="group" aria-label="Places">
          {PLACES.map((p) => (
            <button key={p.name} type="button" className={`${btn} aria-pressed:border-brand aria-pressed:bg-raised`} onClick={() => pick(p.lat, p.lon)} disabled={busy} aria-pressed={lat === p.lat && lon === p.lon}>
              {p.name}
            </button>
          ))}
          <button type="button" className={btn} onClick={here} disabled={busy} data-testid="wx-here">
            Use my location
          </button>
        </div>
        <form className="mt-3 grid gap-3 sm:grid-cols-[1fr_1fr_auto] sm:items-end" onSubmit={submit}>
          <div>
            <label htmlFor={`${id}-lat`} className="text-sm font-medium">
              Latitude
            </label>
            <input id={`${id}-lat`} className={field} value={lat} onChange={(e) => setLat(e.target.value)} inputMode="decimal" data-testid="wx-lat" />
          </div>
          <div>
            <label htmlFor={`${id}-lon`} className="text-sm font-medium">
              Longitude
            </label>
            <input id={`${id}-lon`} className={field} value={lon} onChange={(e) => setLon(e.target.value)} inputMode="decimal" data-testid="wx-lon" />
          </div>
          <button type="submit" className={btn} disabled={busy} data-testid="wx-go">
            {busy ? "Loading…" : "Show weather"}
          </button>
        </form>
        <p className="mt-2 text-xs text-muted">Your position is rounded to about 1 km before FarmExc asks any weather or satellite service.</p>
        {error && (
          <p role="alert" className="mt-2 text-sm text-down" data-testid="wx-error">
            {error}
          </p>
        )}
      </section>

      {report && (
        <div className="grid gap-4 lg:grid-cols-2" data-testid="wx-report">
          <section className={card} aria-labelledby={`${id}-risk`}>
            <h2 id={`${id}-risk`} className="text-lg font-semibold">
              Crop risk
            </h2>
            <p className="mt-1 text-xs text-muted">
              Near {report.position.lat}, {report.position.lon}. General rules of thumb (frost at 0 °C, heat stress from 35 °C, heavy rain from 50 mm a day), not advice for a particular crop.
            </p>
            {signals.length === 0 ? (
              <p className="mt-3 text-sm" data-testid="wx-no-risk">
                No frost, heat, heavy rain or drought in sight.
              </p>
            ) : (
              <ul className="mt-3 space-y-2" data-testid="wx-signals">
                {signals.map((s, i) => (
                  <li key={`${s.kind}-${s.date ?? ""}-${i}`} className={`rounded-md border px-3 py-2 text-sm ${s.severity === "warning" ? "border-down/60" : "border-line"}`}>
                    <span className={`font-semibold ${s.severity === "warning" ? "text-down" : ""}`}>
                      {SIGNAL_LABEL[s.kind] ?? s.kind} {s.severity === "warning" ? "warning" : "watch"}
                    </span>
                    {s.date && <span className="text-muted"> · {weekday(s.date)}</span>}
                    <span className="block text-muted">{s.detail}</span>
                  </li>
                ))}
              </ul>
            )}
            {share !== null && (
              <div className="mt-4" data-testid="wx-rain30">
                <p className="text-sm">
                  Rain in the last 30 days: <strong>{deci(report.rain30dDeciMm)} mm</strong>, {share}% of the long-term normal ({deci(report.normal30dDeciMm)} mm).
                </p>
                <div className="mt-1 h-2 w-full overflow-hidden rounded-full bg-raised" aria-hidden="true">
                  <div className={`h-full ${share < 50 ? "bg-down" : "bg-up"}`} style={{ width: `${Math.min(share, 100)}%` }} />
                </div>
              </div>
            )}
          </section>

          <section className={card} aria-labelledby={`${id}-fc`}>
            <h2 id={`${id}-fc`} className="text-lg font-semibold">
              Forecast
            </h2>
            {days.length === 0 ? (
              <p className="mt-3 text-sm text-muted">No forecast right now.</p>
            ) : (
              <table className="mt-3 w-full text-sm" data-testid="wx-forecast">
                <thead>
                  <tr className="text-left text-muted">
                    <th scope="col" className="py-1 font-medium">
                      Day
                    </th>
                    <th scope="col" className="py-1 text-right font-medium">
                      High °C
                    </th>
                    <th scope="col" className="py-1 text-right font-medium">
                      Low °C
                    </th>
                    <th scope="col" className="py-1 text-right font-medium">
                      Rain mm
                    </th>
                  </tr>
                </thead>
                <tbody className="font-mono tabular-nums">
                  {days.map((d) => (
                    <tr key={d.date} className="border-t border-line">
                      <td className="py-1 font-sans">{weekday(d.date)}</td>
                      <td className="py-1 text-right">{deci(d.tmaxDeciC)}</td>
                      <td className="py-1 text-right">{deci(d.tminDeciC)}</td>
                      <td className="py-1 text-right">{deci(d.rainDeciMm)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </section>

          <section className={card} aria-labelledby={`${id}-fields`} data-testid="wx-fields">
            <h2 id={`${id}-fields`} className="text-lg font-semibold">
              Fields from satellite
            </h2>
            {!fields || !fields.available ? (
              <p className="mt-2 text-sm text-muted">
                {fields?.note ?? "Field mapping is not available right now."} It comes from Google&apos;s Agricultural Understanding layer (India, Indonesia, Malaysia, Vietnam; Kenya, Uganda, Ghana, Rwanda, Zambia and Nigeria are being added).
              </p>
            ) : (
              <div className="mt-2 text-sm">
                <p>
                  <strong>{fields.fieldCount}</strong> fields covering <strong>{hectares(fields.fieldAreaM2)} ha</strong> in the square kilometre around this point
                  {fields.capturedAt ? `, imagery of ${fields.capturedAt}` : ""}.
                </p>
                {(fields.crops ?? []).length > 0 && (
                  <ul className="mt-2 list-disc pl-5">
                    {fields.crops!.map((c) => (
                      <li key={c.crop}>
                        {c.crop}: {c.fields} fields, {hectares(c.areaM2)} ha
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            )}
          </section>

          <section className={card} aria-labelledby={`${id}-src`}>
            <h2 id={`${id}-src`} className="text-lg font-semibold">
              Sources
            </h2>
            <ul className="mt-2 space-y-1 text-sm text-muted" data-testid="wx-credits">
              {[...(report.attribution ?? []), ...(fields?.available ? (fields.attribution ?? []) : [])].map((a) => (
                <li key={a}>{a}</li>
              ))}
            </ul>
            {(report.problems ?? []).length > 0 && <p className="mt-2 text-sm text-down">Some sources did not answer this time: {report.problems!.join("; ")}.</p>}
            <p className="mt-2 text-xs text-muted">Free public data. If you list a harvest under No Harvest Wasted, FarmExc checks this forecast for you every few hours and alerts you before frost, heat or heavy rain.</p>
          </section>
        </div>
      )}
    </div>
  );
}
