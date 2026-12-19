"use client";

import { useState } from "react";

const W = 800;
const H = 220;
const PAD = { l: 64, r: 12, t: 12, b: 26 };

export interface YearPoint {
  year: number;
  value: number; // hundredths
}

/** Yearly figures as a line, with a crosshair and the value under the pointer. */
export function YearChart({ points, label, fmt, testid = "year-chart" }: { points: YearPoint[]; label: string; fmt: (h: number) => string; testid?: string }) {
  const [hover, setHover] = useState<number | null>(null);
  if (points.length < 2) return null;
  const vals = points.map((p) => p.value);
  const lo0 = Math.min(...vals);
  const hi = Math.max(...vals);
  const lo = lo0 > 0 && lo0 > hi * 0.5 ? lo0 : 0; // start at zero unless the line would be flat
  const step = niceStep((hi - lo) / 4);
  const y0 = Math.floor(lo / step) * step;
  const y1 = Math.max(Math.ceil(hi / step) * step, y0 + step);
  const x = (i: number) => PAD.l + (i * (W - PAD.l - PAD.r)) / (points.length - 1);
  const y = (v: number) => PAD.t + ((y1 - v) * (H - PAD.t - PAD.b)) / (y1 - y0);
  const d = points.map((p, i) => `${i ? "L" : "M"}${x(i).toFixed(1)},${y(p.value).toFixed(1)}`).join("");
  const grid: number[] = [];
  for (let v = y0; v <= y1; v += step) grid.push(v);
  const every = Math.max(1, Math.ceil(points.length / 9));
  const hp = hover !== null ? points[hover] : undefined;

  const onMove = (e: React.PointerEvent<SVGSVGElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    const px = ((e.clientX - r.left) / r.width) * W;
    const i = Math.round(((px - PAD.l) / (W - PAD.l - PAD.r)) * (points.length - 1));
    setHover(Math.max(0, Math.min(points.length - 1, i)));
  };

  return (
    <div className="relative" dir="ltr">
      <svg viewBox={`0 0 ${W} ${H}`} className="h-auto w-full touch-none" role="img" aria-label={label} onPointerMove={onMove} onPointerLeave={() => setHover(null)} data-testid={testid}>
        {grid.map((v) => (
          <g key={v}>
            <line x1={PAD.l} x2={W - PAD.r} y1={y(v)} y2={y(v)} className="stroke-line" strokeWidth={1} />
            <text x={PAD.l - 6} y={y(v) + 4} textAnchor="end" className="fill-muted text-[11px]">
              {fmt(v)}
            </text>
          </g>
        ))}
        {points.map((p, i) =>
          i % every === 0 || i === points.length - 1 ? (
            <text key={p.year} x={x(i)} y={H - 8} textAnchor="middle" className="fill-muted text-[11px]">
              {p.year}
            </text>
          ) : null,
        )}
        <path d={d} fill="none" className="stroke-brand" strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" />
        {hp && hover !== null && (
          <g>
            <line x1={x(hover)} x2={x(hover)} y1={PAD.t} y2={H - PAD.b} className="stroke-muted" strokeWidth={1} strokeDasharray="3 3" />
            <circle cx={x(hover)} cy={y(hp.value)} r={4} className="fill-brand stroke-surface" strokeWidth={2} />
          </g>
        )}
      </svg>
      {hp && hover !== null && (
        <div
          className="pointer-events-none absolute top-1 rounded-md border border-line bg-surface px-2 py-1 text-xs shadow"
          style={{ left: `${Math.min(80, Math.max(4, (x(hover) / W) * 100 - 6))}%` }}
          data-testid={`${testid}-tip`}
        >
          <span className="text-muted">{hp.year}</span> <span className="font-mono font-semibold tabular-nums">{fmt(hp.value)}</span>
        </div>
      )}
    </div>
  );
}

/** 1, 2 or 5 × a power of ten, at least the given step. */
export function niceStep(raw: number): number {
  const r = Math.max(raw, 1);
  const p = 10 ** Math.floor(Math.log10(r));
  for (const m of [1, 2, 5, 10]) if (m * p >= r) return m * p;
  return 10 * p;
}
