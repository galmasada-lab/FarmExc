"use client";

import { useEffect, useId, useState } from "react";
import { ApiError } from "@/lib/api";
import { farmerSignIn, getCrops, getInvite, getMe, INVITE_RE, joinFarm, normalizePhone, sendCode, type Crop, type FarmerView, type PublicInvite } from "@/lib/farmer";
import { clearSession, loadSession, saveSession } from "@/lib/session";
import { FarmerHome } from "./FarmerHome";

const field = "w-full rounded-md border border-line bg-bg px-3 py-2 text-base text-fg aria-[invalid=true]:border-down";
const button = "rounded-md bg-brand px-5 py-2.5 text-sm font-semibold text-brand-fg hover:opacity-90 disabled:opacity-60";

const LANGS = [
  ["en", "English"],
  ["sw", "Kiswahili"],
  ["fr", "Français"],
  ["ar", "العربية"],
  ["es", "Español"],
  ["pt", "Português"],
  ["he", "עברית"],
] as const;

type Step = { s: "checking" } | { s: "phone" } | { s: "code"; phone: string; demo?: string } | { s: "join"; token: string } | { s: "home"; token: string; view: FarmerView };

export function explain(e: unknown): string {
  if (e instanceof ApiError) {
    if (e.status === 0 || e.status >= 500) return e.status === 503 && e.message ? sentence(e.message) : "The FarmExc server isn't reachable right now. Please try again in a minute.";
    return sentence(e.message);
  }
  return "Something went wrong. Please try again.";
}

const sentence = (m: string) => m.charAt(0).toUpperCase() + m.slice(1) + (/[.!?]$/.test(m) ? "" : ".");

/** Phone + one-time code → crop and location → the farmer's home with the ladder. */
export function FarmerJoin() {
  const [step, setStep] = useState<Step>({ s: "checking" });
  const [phone, setPhone] = useState("");
  const [lang, setLang] = useState("en");
  const [code, setCode] = useState("");
  const [crops, setCrops] = useState<Crop[]>([]);
  const [whatsapp, setWhatsapp] = useState("");
  const [crop, setCrop] = useState("");
  const [lat, setLat] = useState("");
  const [lon, setLon] = useState("");
  const [invite, setInvite] = useState<PublicInvite | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [locNote, setLocNote] = useState("");
  const ids = { phone: useId(), lang: useId(), code: useId(), crop: useId(), lat: useId(), lon: useId(), err: useId() };

  const home = async (token: string) => {
    try {
      const view = await getMe(token);
      setStep(view.ladder.rung === 0 ? { s: "join", token } : { s: "home", token, view });
    } catch (e) {
      if (e instanceof ApiError && (e.status === 401 || e.status === 404)) {
        if (e.status === 401) clearSession();
        setStep({ s: "phone" });
        return;
      }
      setError(explain(e));
      setStep({ s: "phone" });
    }
  };

  useEffect(() => {
    const i = new URLSearchParams(window.location.search).get("i")?.toLowerCase() ?? "";
    if (INVITE_RE.test(i)) {
      getInvite(i)
        .then(setInvite)
        .catch(() => setInvite(null));
    }
    getCrops()
      .then((c) => {
        setCrops(c.crops);
        setWhatsapp(c.whatsappLink ?? "");
      })
      .catch(() => setCrops([]));
    const s = loadSession();
    if (s && /^f-[0-9a-f]{12}$/.test(s.account)) void home(s.token);
    else setStep({ s: "phone" });
  }, []);

  const run = async (f: () => Promise<void>) => {
    setBusy(true);
    setError("");
    try {
      await f();
    } catch (e) {
      setError(explain(e));
    } finally {
      setBusy(false);
    }
  };

  const submitPhone = (e: React.FormEvent) => {
    e.preventDefault();
    const p = normalizePhone(phone);
    if (!p) {
      setError("Enter your mobile number with the country code, for example +254 712 345 678.");
      return;
    }
    void run(async () => {
      const r = await sendCode(p, lang);
      setCode("");
      setStep({ s: "code", phone: p, demo: r.demoCode });
    });
  };

  const submitCode = (e: React.FormEvent, phoneNo: string) => {
    e.preventDefault();
    if (!/^\d{6}$/.test(code.trim())) {
      setError("The code has 6 digits.");
      return;
    }
    void run(async () => {
      const s = await farmerSignIn(phoneNo, code.trim(), invite?.code ?? "");
      saveSession(s);
      await home(s.token);
    });
  };

  const locate = () => {
    if (!("geolocation" in navigator)) {
      setLocNote("This browser can't share a location. Type it below.");
      return;
    }
    setLocNote("Finding your location…");
    navigator.geolocation.getCurrentPosition(
      (p) => {
        setLat(p.coords.latitude.toFixed(4));
        setLon(p.coords.longitude.toFixed(4));
        setLocNote("Location found.");
      },
      () => setLocNote("We couldn't get the location. Type it below, or try again outside."),
      { enableHighAccuracy: false, timeout: 15000 },
    );
  };

  const submitJoin = (e: React.FormEvent, token: string) => {
    e.preventDefault();
    if (!crop) {
      setError("Choose your main crop.");
      return;
    }
    if (!lat.trim() || !lon.trim()) {
      setError("Share your farm's location, or type its latitude and longitude.");
      return;
    }
    void run(async () => {
      const view = await joinFarm(token, crop, lat.trim(), lon.trim());
      setStep({ s: "home", token, view });
    });
  };

  const errorLine = error && (
    <p id={ids.err} role="alert" className="text-sm text-down">
      {error}
    </p>
  );
  const invited = invite && (
    <p className="rounded-md border border-line bg-raised px-3 py-2 text-sm" data-testid="invited-by">
      Invited by <strong>{invite.orgName}</strong>
    </p>
  );

  if (step.s === "checking") return <p className="text-muted">Loading…</p>;
  if (step.s === "home")
    return (
      <FarmerHome
        token={step.token}
        initial={step.view}
        onSignOut={() => {
          clearSession();
          setStep({ s: "phone" });
        }}
      />
    );

  return (
    <div className="grid gap-4 rounded-xl border border-line bg-surface p-5 sm:p-6" data-testid="farmer-join">
      {invited}
      {step.s === "phone" && (
        <form onSubmit={submitPhone} noValidate className="grid gap-4">
          <h2 className="text-lg font-semibold">Step 1 of 2: your phone</h2>
          <div>
            <label htmlFor={ids.phone} className="block text-sm font-medium">
              Mobile number, with country code
            </label>
            <input
              id={ids.phone}
              type="tel"
              inputMode="tel"
              autoComplete="tel"
              value={phone}
              onChange={(e) => setPhone(e.target.value)}
              placeholder="+254 712 345 678"
              maxLength={24}
              className={`${field} mt-1`}
              aria-invalid={!!error}
              aria-describedby={error ? ids.err : undefined}
            />
          </div>
          <div>
            <label htmlFor={ids.lang} className="block text-sm font-medium">
              Language for messages
            </label>
            <select id={ids.lang} value={lang} onChange={(e) => setLang(e.target.value)} className={`${field} mt-1`}>
              {LANGS.map(([v, l]) => (
                <option key={v} value={v}>
                  {l}
                </option>
              ))}
            </select>
          </div>
          <p className="text-sm text-muted">No password and no form. We send a 6-digit code to this number.</p>
          {whatsapp && (
            <p className="text-sm">
              Or{" "}
              <a href={invite ? whatsapp.replace(/\?text=.*$/, `?text=${encodeURIComponent(`JOIN ${invite.code}`)}`) : whatsapp} className="font-semibold underline underline-offset-2" data-testid="join-whatsapp">
                join on WhatsApp
              </a>{" "}
              with one message, no code needed.
            </p>
          )}
          <div className="flex flex-wrap items-center gap-3">
            <button type="submit" disabled={busy} className={button}>
              {busy ? "Sending…" : "Send me a code"}
            </button>
            {errorLine}
          </div>
        </form>
      )}
      {step.s === "code" && (
        <form onSubmit={(e) => submitCode(e, step.phone)} noValidate className="grid gap-4">
          <h2 className="text-lg font-semibold">Enter the code</h2>
          {step.demo ? (
            <p className="rounded-md border border-line bg-raised px-3 py-2 text-sm" data-testid="demo-code">
              Simulation: no text message is sent until SMS is connected at launch. Your code is <strong className="font-mono">{step.demo}</strong>.
            </p>
          ) : (
            <p className="text-sm text-muted">We sent a code to {step.phone}. It is valid for 10 minutes.</p>
          )}
          <div>
            <label htmlFor={ids.code} className="block text-sm font-medium">
              6-digit code
            </label>
            <input
              id={ids.code}
              inputMode="numeric"
              autoComplete="one-time-code"
              maxLength={6}
              value={code}
              onChange={(e) => setCode(e.target.value.replace(/\D/g, ""))}
              className={`${field} mt-1 font-mono tracking-widest`}
              aria-invalid={!!error}
              aria-describedby={error ? ids.err : undefined}
            />
          </div>
          <div className="flex flex-wrap items-center gap-3">
            <button type="submit" disabled={busy} className={button}>
              {busy ? "Checking…" : "Continue"}
            </button>
            <button type="button" className="text-sm underline underline-offset-2" onClick={() => setStep({ s: "phone" })}>
              Use another number
            </button>
            {errorLine}
          </div>
        </form>
      )}
      {step.s === "join" && (
        <form onSubmit={(e) => submitJoin(e, step.token)} noValidate className="grid gap-4">
          <h2 className="text-lg font-semibold">Step 2 of 2: your crop and your farm</h2>
          <div>
            <label htmlFor={ids.crop} className="block text-sm font-medium">
              Main crop
            </label>
            <select id={ids.crop} value={crop} onChange={(e) => setCrop(e.target.value)} className={`${field} mt-1`}>
              <option value="">Choose…</option>
              {crops.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </select>
          </div>
          <fieldset className="grid gap-2">
            <legend className="text-sm font-medium">Farm location</legend>
            <div>
              <button type="button" onClick={locate} className="rounded-md border border-line px-4 py-2 text-sm font-medium hover:bg-raised">
                Use my location
              </button>
              {locNote && (
                <span className="ml-3 text-sm text-muted" role="status">
                  {locNote}
                </span>
              )}
            </div>
            <div className="grid grid-cols-2 gap-3">
              <div>
                <label htmlFor={ids.lat} className="block text-xs text-muted">
                  Latitude
                </label>
                <input id={ids.lat} inputMode="decimal" value={lat} onChange={(e) => setLat(e.target.value)} placeholder="-1.2921" className={`${field} mt-1 font-mono`} />
              </div>
              <div>
                <label htmlFor={ids.lon} className="block text-xs text-muted">
                  Longitude
                </label>
                <input id={ids.lon} inputMode="decimal" value={lon} onChange={(e) => setLon(e.target.value)} placeholder="36.8219" className={`${field} mt-1 font-mono`} />
              </div>
            </div>
            <p className="text-xs text-muted">Used for weather alerts for your fields. Buyers never see the exact spot.</p>
          </fieldset>
          <div className="flex flex-wrap items-center gap-3">
            <button type="submit" disabled={busy} className={button}>
              {busy ? "Saving…" : "Get my free prices and weather"}
            </button>
            {errorLine}
          </div>
        </form>
      )}
    </div>
  );
}
