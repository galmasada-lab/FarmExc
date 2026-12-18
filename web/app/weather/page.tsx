import type { Metadata } from "next";
import { Languages } from "@/components/agdata/Languages";
import { WeatherDesk } from "@/components/agdata/WeatherDesk";

export const metadata: Metadata = {
  title: "Weather and crop risk",
  description: "Free 9-day forecast, the last 30 days against the normal, frost, heat, heavy-rain and drought warnings, and satellite field mapping for any farm.",
};

export default function WeatherPage() {
  return (
    <div className="mx-auto max-w-page space-y-6 px-4 py-10 md:py-12">
      <div className="max-w-3xl">
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Weather and crop risk</h1>
        <p className="mt-3 text-muted">
          A 9-day forecast for any farm in the world, the rain of the last 30 days against the long-term normal, and warnings before frost, heat, heavy rain or
          drought. In Africa FarmExc adds TomorrowNow&apos;s farm-level forecasts once they are switched on. Free for every farmer, no account needed.
        </p>
      </div>
      <WeatherDesk />
      <Languages />
    </div>
  );
}
