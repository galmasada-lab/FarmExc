#!/usr/bin/env python3
"""Generate the voice-over clips with free Microsoft Edge neural voices (edge-tts).

Writes audio/vo/<lang>/<scene_id>.mp3 for every scene that has narration.
A clip is regenerated only when its text or voice changed (a .txt sidecar keeps
what was spoken). Voices are set in timeline.json -> "voices".
A scene may give "vo_tts" to change pronunciation only (e.g. FarmExc in Hebrew)
while the subtitle keeps "vo".

Needs: pip install edge-tts, and network access to speech.platform.bing.com.
Usage: python3 engine/tts.py [--lang he|en|all] [--force]
"""
from __future__ import annotations

import argparse
import asyncio
import json
import os
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent


async def speak(text, voice, out: Path, rate):
    """Write the MP3 and a .words.json with each spoken word's start/end (seconds)."""
    import edge_tts
    proxy = os.environ.get("HTTPS_PROXY") or os.environ.get("https_proxy")
    comm = edge_tts.Communicate(text, voice, rate=rate, proxy=proxy, boundary="WordBoundary")
    words = []
    with open(out, "wb") as f:
        async for chunk in comm.stream():
            if chunk["type"] == "audio":
                f.write(chunk["data"])
            elif chunk["type"] == "WordBoundary":
                st = chunk["offset"] / 1e7
                words.append([round(st, 3), round(st + chunk["duration"] / 1e7, 3), chunk["text"]])
    out.with_suffix(".words.json").write_text(json.dumps(words, ensure_ascii=False), encoding="utf-8")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--lang", default="all")
    ap.add_argument("--force", action="store_true")
    args = ap.parse_args()
    try:
        import edge_tts  # noqa: F401
    except ImportError:
        sys.exit("edge-tts is not installed: pip install edge-tts")
    cfg = json.loads((ROOT / "timeline.json").read_text(encoding="utf-8"))
    voices = cfg.get("voices", {})
    rates = cfg.get("voice_rate", "+0%")
    langs = cfg["languages"] if args.lang == "all" else [args.lang]
    for lang in langs:
        voice = voices[lang]
        rate = rates.get(lang, "+0%") if isinstance(rates, dict) else rates
        d = ROOT / "audio" / "vo" / lang
        d.mkdir(parents=True, exist_ok=True)
        for sc in cfg["scenes"]:
            text = (sc.get("vo_tts") or {}).get(lang) or (sc.get("vo") or {}).get(lang)
            if not text:
                continue
            out = d / f"{sc['id']}.mp3"
            side = d / f"{sc['id']}.txt"
            key = f"{voice}|{rate}|{text}"
            fresh = out.exists() and side.exists() and out.with_suffix(".words.json").exists()
            if fresh and side.read_text(encoding="utf-8") == key and not args.force:
                print(f"  {lang} {sc['id']:<16} unchanged")
                continue
            for attempt in range(3):
                try:
                    asyncio.run(speak(text, voice, out, rate))
                    if out.stat().st_size > 1000:
                        break
                except Exception as e:  # network hiccup: retry
                    err = e
            else:
                sys.exit(f"TTS failed for {lang}/{sc['id']}: {err!r}")
            side.write_text(key, encoding="utf-8")
            print(f"  {lang} {sc['id']:<16} ok")
        # remove clips of scenes that no longer exist
        ids = {s["id"] for s in cfg["scenes"]}
        for p in d.glob("*.mp3"):
            if p.stem not in ids and p.stem != "full":
                p.unlink()
                p.with_suffix(".txt").unlink(missing_ok=True)
                p.with_suffix(".words.json").unlink(missing_ok=True)


if __name__ == "__main__":
    main()
