"use client";

import { useEffect, useRef, useState } from "react";
import { INTERVALS, INTERVAL_LABELS, gridLines, mergeCandles, priceScale, timeLabel, type Candle, type Interval } from "@/lib/chart";
import { formatPrice } from "@/lib/money";
import type { MarketStream } from "@/lib/stream";

const VOLUME_SHARE = 0.18; // bottom part of the plot used by volume bars
const AXIS_W = 64; // right price axis
const AXIS_H = 22; // bottom time axis

function cssColor(name: string, alpha = 1): string {
  const v = getComputedStyle(document.documentElement).getPropertyValue(`--${name}`).trim() || "128 128 128";
  return `rgb(${v} / ${alpha})`;
}

/** Live OHLCV bars of one contract, drawn on a canvas; the text summary is what screen readers get. */
export function PriceChart({
  stream,
  symbol,
  tickCents,
  settlementCents,
}: {
  stream: MarketStream | null;
  symbol: string | null;
  tickCents: number;
  settlementCents?: number;
}) {
  const [iv, setIv] = useState<Interval>("1m");
  const [data, setData] = useState<{ key: string; ready: boolean; bars: Candle[] }>({ key: "", ready: false, bars: [] });
  const [hover, setHover] = useState<number | null>(null);
  const [theme, setTheme] = useState(0);
  const [width, setWidth] = useState(0);
  const box = useRef<HTMLDivElement>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  const key = symbol ? `${symbol}:${iv}` : "";

  useEffect(() => {
    if (!stream || !symbol) return;
    const k = `${symbol}:${iv}`;
    setData({ key: k, ready: false, bars: [] });
    setHover(null);
    return stream.subscribe(`ohlcv:${symbol}:${iv}`, (kind, d) => {
      const add = Array.isArray(d) ? d : [d];
      setData((cur) => ({ key: k, ready: true, bars: mergeCandles(kind === "snapshot" || cur.key !== k ? [] : cur.bars, add, 120) }));
    });
  }, [stream, symbol, iv]);

  // Redraw on resize and when the theme (CSS colours) changes.
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const inner = () => Math.max(0, el.clientWidth - 16); // minus the px-2 padding
    const ro = new ResizeObserver(() => setWidth(inner()));
    ro.observe(el);
    setWidth(inner());
    const mo = new MutationObserver(() => setTheme((t) => t + 1));
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ["class"] });
    return () => {
      ro.disconnect();
      mo.disconnect();
    };
  }, []);

  const bars = data.key === key ? data.bars : [];
  const height = width < 500 ? 220 : 300;

  useEffect(() => {
    const cv = canvas.current;
    if (!cv || !width) return;
    const dpr = window.devicePixelRatio || 1;
    cv.width = Math.round(width * dpr);
    cv.height = Math.round(height * dpr);
    const g = cv.getContext("2d");
    if (!g) return;
    g.setTransform(dpr, 0, 0, dpr, 0, 0);
    g.clearRect(0, 0, width, height);
    const plotW = width - AXIS_W;
    const plotH = height - AXIS_H;
    const priceH = plotH * (1 - VOLUME_SHARE) - 6;
    const scale = priceScale(bars, height < 260 ? 4 : 6, tickCents, settlementCents);
    g.font = '11px "JetBrains Mono Variable", ui-monospace, monospace';
    g.textBaseline = "middle";
    const muted = cssColor("muted");
    if (!scale) return;
    const y = (p: number) => 4 + ((scale.hi - p) / (scale.hi - scale.lo)) * (priceH - 8);

    // Grid and price axis.
    g.strokeStyle = cssColor("line", 0.7);
    g.lineWidth = 1;
    g.fillStyle = muted;
    // The last-price marker owns its spot on the axis; grid labels under it are skipped.
    const markY = bars.length ? y(bars[bars.length - 1]!.close) : null;
    for (const p of gridLines(scale)) {
      const yy = Math.round(y(p)) + 0.5;
      g.beginPath();
      g.moveTo(0, yy);
      g.lineTo(plotW, yy);
      g.stroke();
      if (markY === null || Math.abs(yy - markY) >= 15) g.fillText(formatPrice(p), plotW + 6, yy);
    }
    // Settlement reference.
    if (settlementCents !== undefined && settlementCents >= scale.lo && settlementCents <= scale.hi) {
      const yy = Math.round(y(settlementCents)) + 0.5;
      g.setLineDash([4, 4]);
      g.strokeStyle = cssColor("muted", 0.8);
      g.beginPath();
      g.moveTo(0, yy);
      g.lineTo(plotW, yy);
      g.stroke();
      g.setLineDash([]);
    }
    if (!bars.length) return;

    const slots = Math.max(bars.length, 30);
    const slot = plotW / slots;
    const bodyW = Math.max(1, Math.min(14, slot * 0.7));
    const x0 = plotW - bars.length * slot;
    const maxVol = Math.max(1, ...bars.map((b) => b.volume));
    const up = cssColor("up");
    const down = cssColor("down");
    bars.forEach((b, i) => {
      const cx = x0 + i * slot + slot / 2;
      const col = b.close >= b.open ? up : down;
      g.strokeStyle = col;
      g.fillStyle = col;
      g.beginPath();
      g.moveTo(Math.round(cx) + 0.5, y(b.high));
      g.lineTo(Math.round(cx) + 0.5, y(b.low));
      g.stroke();
      const top = y(Math.max(b.open, b.close));
      const h = Math.max(1, y(Math.min(b.open, b.close)) - top);
      g.fillRect(cx - bodyW / 2, top, bodyW, h);
      // Volume.
      const vh = ((plotH * VOLUME_SHARE) * b.volume) / maxVol;
      g.globalAlpha = 0.35;
      g.fillRect(cx - bodyW / 2, plotH - vh, bodyW, vh);
      g.globalAlpha = 1;
      if (i === hover) {
        g.strokeStyle = cssColor("fg", 0.35);
        g.strokeRect(cx - slot / 2 + 0.5, 0.5, slot - 1, plotH - 1);
      }
    });
    // Last price marker on the axis.
    const last = bars[bars.length - 1]!;
    const ly = y(last.close);
    g.fillStyle = last.close >= last.open ? up : down;
    g.fillRect(plotW + 2, ly - 8, AXIS_W - 2, 16);
    g.fillStyle = cssColor("bg");
    g.fillText(formatPrice(last.close), plotW + 6, ly);
    // Time axis: about one label per 90 px.
    g.fillStyle = muted;
    g.textBaseline = "alphabetic";
    const every = Math.max(1, Math.ceil(90 / slot));
    for (let i = bars.length - 1; i >= 0; i -= every) {
      const cx = x0 + i * slot + slot / 2;
      const label = timeLabel(bars[i]!.time, iv);
      const w = g.measureText(label).width;
      if (cx - w / 2 < 0) break;
      g.fillText(label, cx - w / 2, height - 6);
    }
  }, [bars, width, height, tickCents, settlementCents, hover, iv, theme]);

  const last = bars.at(-1);
  const shown = hover !== null ? bars[hover] : last;
  const hi = bars.length ? Math.max(...bars.map((b) => b.high)) : undefined;
  const lo = bars.length ? Math.min(...bars.map((b) => b.low)) : undefined;
  const summary = !data.ready
    ? "Loading price chart."
    : bars.length
      ? `Price chart, ${INTERVAL_LABELS[iv]} bars: ${bars.length} bar${bars.length === 1 ? "" : "s"}, last close ${formatPrice(last!.close)}, high ${formatPrice(hi!)}, low ${formatPrice(lo!)}.`
      : `Price chart, ${INTERVAL_LABELS[iv]} bars: no trades yet.`;

  const onMove = (e: React.PointerEvent<HTMLCanvasElement>) => {
    if (!bars.length) return;
    const r = e.currentTarget.getBoundingClientRect();
    const plotW = r.width - AXIS_W;
    const slot = plotW / Math.max(bars.length, 30);
    const i = Math.floor((e.clientX - r.left - (plotW - bars.length * slot)) / slot);
    setHover(i >= 0 && i < bars.length ? i : null);
  };

  return (
    <section aria-labelledby="chart-h" className="rounded-xl border border-line bg-surface" data-testid="chart">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line px-4 py-2">
        <h2 id="chart-h" className="text-sm font-semibold">
          Price <span className="font-normal text-muted">(UTC)</span>
        </h2>
        <div role="group" aria-label="Bar interval" className="flex gap-1">
          {INTERVALS.map((v) => (
            <button
              key={v}
              type="button"
              aria-pressed={iv === v}
              aria-label={`${INTERVAL_LABELS[v]} bars`}
              onClick={() => setIv(v)}
              className={`rounded px-2 py-1 font-mono text-xs ${iv === v ? "bg-raised font-semibold text-fg" : "text-muted hover:bg-raised"}`}
            >
              {v}
            </button>
          ))}
        </div>
      </div>
      <div className="px-4 pt-2 text-xs" data-testid="chart-ohlc" aria-hidden="true">
        {shown ? (
          <span className="tabular font-mono text-muted">
            {timeLabel(shown.time, iv)} O <span className="text-fg">{formatPrice(shown.open)}</span> H{" "}
            <span className="text-fg">{formatPrice(shown.high)}</span> L <span className="text-fg">{formatPrice(shown.low)}</span> C{" "}
            <span className="text-fg">{formatPrice(shown.close)}</span> Vol <span className="text-fg">{shown.volume}</span>
          </span>
        ) : (
          <span className="text-muted">{data.ready ? "No trades in this interval yet; the dashed line is the settlement price." : "Loading…"}</span>
        )}
      </div>
      <div ref={box} className="relative px-2 pb-2" aria-busy={!data.ready}>
        <canvas
          ref={canvas}
          role="img"
          aria-label={summary}
          data-testid="chart-canvas"
          data-bars={bars.length}
          style={{ width: "100%", height }}
          className="block"
          onPointerMove={onMove}
          onPointerLeave={() => setHover(null)}
        />
      </div>
    </section>
  );
}
