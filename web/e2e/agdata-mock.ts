import type { Route } from "@playwright/test";

// Mock of the outside-data API (server/internal/agdata, api/agdata.go), shaped like the server's
// answers. Dates follow FIXED_NOW (4 Dec 2026).

const day = (date: string, tmax: number | null, tmin: number | null, rain: number | null) => ({ date, tmaxDeciC: tmax, tminDeciC: tmin, rainDeciMm: rain });

const FORECAST = [
  day("2026-12-04", 262, 151, 12),
  day("2026-12-05", 354, 160, 0),
  day("2026-12-06", 301, 158, 625),
  day("2026-12-07", 249, 149, 31),
  day("2026-12-08", 251, 150, 0),
  day("2026-12-09", 255, 152, 0),
  day("2026-12-10", 257, 147, 4),
  day("2026-12-11", 250, 146, 0),
  day("2026-12-12", 248, 145, 0),
];

function weather(lat: string, lon: string) {
  const africa = Number(lat) > -35 && Number(lat) < 38 && Number(lon) > -18 && Number(lon) < 52;
  return {
    position: { lat, lon },
    forecast: FORECAST,
    africaForecast: africa ? [day("2026-12-06", null, null, 702)] : null,
    recent: [day("2026-12-01", 270, 140, 0), day("2026-12-02", 275, 142, 3)],
    rain30dDeciMm: 312,
    normal30dDeciMm: 1040,
    signals: [
      { kind: "heat", date: "2026-12-05", severity: "watch", detail: "maximum 35.4 °C" },
      { kind: "heavy_rain", date: "2026-12-06", severity: "warning", detail: "70.2 mm of rain" },
      { kind: "drought", severity: "watch", detail: "31.2 mm of rain in the last 30 days, 30% of the normal 104.0 mm" },
    ],
    attribution: [
      "Weather forecast from MET Norway (api.met.no), CC BY 4.0",
      "Observed weather from the NASA Langley Research Center POWER Project",
      ...(africa ? ["Forecast from TomorrowNow Global Access Platform"] : []),
    ],
  };
}

function fields(lat: string, lon: string) {
  if (lat === "18.52") {
    return {
      position: { lat, lon },
      available: true,
      dataVersion: "1",
      fieldCount: 41,
      fieldAreaM2: 612_000,
      byType: [{ type: "field", count: 41, areaM2: 612_000 }],
      crops: [
        { crop: "sugarcane", fields: 20, areaM2: 350_000 },
        { crop: "onion", fields: 21, areaM2: 262_000 },
      ],
      capturedAt: "2026-10-02",
      attribution: ["Field data from Google Agricultural Understanding"],
    };
  }
  return {
    position: { lat, lon },
    available: false,
    note: "Field mapping is not switched on yet: it needs a Google Cloud project allowlisted for the Agricultural Understanding API.",
    fieldCount: 0,
    fieldAreaM2: 0,
    byType: null,
    crops: null,
    attribution: null,
  };
}

const LANGS = ["Amharic", "Hausa", "Igbo", "Kinyarwanda", "Luganda", "Shona", "Swahili", "Twi", "Wolof", "Yoruba", "Zulu"].map((name) => ({
  code: name.slice(0, 3).toLowerCase(),
  name,
  speech: name !== "Zulu",
  text: true,
  datasets: ["waxal-asr"],
  commercialOk: name !== "Zulu",
}));

const DATASETS = [
  { id: "waxal-asr", name: "WAXAL speech recognition (Google Research and African universities)", kind: "speech", license: "CC BY 4.0 / CC BY-SA 4.0", commercialOk: true, url: "https://huggingface.co/datasets/google/WaxalNLP", note: "" },
  { id: "mafand", name: "MAFAND-MT translation (Masakhane)", kind: "text", license: "CC BY-NC 4.0", commercialOk: false, url: "https://huggingface.co/datasets/masakhane/mafand", note: "" },
];

const ok = (route: Route, data: unknown) => route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ mode: "simulation", data }) });
const err = (route: Route, status: number, error: string) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify({ mode: "simulation", error }) });

/** Answers /api/v1/agdata/*; false for any other path. */
export async function handleAgdata(route: Route, url: URL): Promise<boolean> {
  if (!url.pathname.startsWith("/api/v1/agdata/")) return false;
  const lat = url.searchParams.get("lat") ?? "";
  const lon = url.searchParams.get("lon") ?? "";
  const valid = /^[+-]?\d{1,3}(\.\d{1,4})?$/.test(lat) && /^[+-]?\d{1,3}(\.\d{1,4})?$/.test(lon) && Math.abs(Number(lat)) <= 90 && Math.abs(Number(lon)) <= 180;
  switch (url.pathname) {
    case "/api/v1/agdata/weather":
      if (!valid) return err(route, 400, "agdata: lat must be -90..90 and lon -180..180, at most 4 decimals").then(() => true);
      if (lat === "0" && lon === "0") return err(route, 502, "weather sources unavailable, try again later").then(() => true);
      return ok(route, weather(lat, lon)).then(() => true);
    case "/api/v1/agdata/fields":
      if (!valid) return err(route, 400, "bad position").then(() => true);
      return ok(route, fields(lat, lon)).then(() => true);
    case "/api/v1/agdata/languages":
      return ok(route, { languages: LANGS, datasets: DATASETS }).then(() => true);
    case "/api/v1/agdata/sources":
      return ok(route, []).then(() => true);
  }
  return err(route, 404, "not found").then(() => true);
}
