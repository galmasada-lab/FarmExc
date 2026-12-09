# FarmExc promo video ("גידל וזרק לפח" → נמכר ב-FarmExc)

A self-contained video project for the ~71 s explainer for investors and farmers.
It does **not** touch the FarmExc app, database or deploy config: nothing outside `promo-video/` reads or imports it.

## Render (one command)

```bash
cd promo-video
./render.sh               # Hebrew  -> output/farmexc-promo-he.mp4
./render.sh --lang en     # English -> output/farmexc-promo-en.mp4
./render.sh --lang all    # both
```

Needs `ffmpeg` and Python 3 with Pillow built with libraqm (Hebrew right-to-left shaping; the script stops with a clear message if it is missing). A full render takes about 1 minute per language.

Other modes:

| Command | What it does |
|---|---|
| `./render.sh --stills` | One PNG per scene in `output/stills/<lang>/` for a fast visual check |
| `./render.sh --only s07_flow` | Render one or more scenes (comma-separated) |
| `./render.sh --check` | Validate all text layouts and write `output/MISSING-MEDIA-<lang>.md`, no video |
| `./render.sh --script` | Regenerate `SCRIPT.md` from `timeline.json` |
| `./render.sh --no-subs` | Hide the narration subtitles (e.g. once real voice-over is in) |

## Folders

| Folder | Put here |
|---|---|
| `scenes/` | Footage or stills, named by slot: `01_farmer_field`, `02_dumping_produce`, `03_buyer_receiving`, optional `04_end_background` (`.mp4 .mov .webm` or `.jpg .png`). Any size or aspect: it is cropped to fill 1920×1080. Stills get a slow push-in. Until a file exists, a drawn placeholder with an orange "missing footage" tag is shown. |
| `data-slides/` | The numbers, labels and sources for the data scenes (`world`, `israel`, `regions`, `bangladesh`). Edit the JSON and re-render. |
| `flow/` | The 4 FarmExc steps (list surplus → global match → escrow → deal closed), result line and disclaimer. |
| `audio/vo/he/`, `audio/vo/en/` | Voice-over: one clip per scene named by scene id (`s01_grew.wav` …) or a single `full.wav`. Each clip starts 0.3 s into its scene. |
| `audio/music/` | Background track (first audio file found). Without one, a synthetic placeholder pad is generated. Music is lowered automatically when voice-over exists; final mix is normalised to −16 LUFS. |
| `assets/` | `fonts/Heebo` (SIL OFL), optional `logo.png` (transparent) for the end card. |
| `output/` | Render results. Not committed. |

## Timing and text

`timeline.json` is the single source of truth: scene order, durations, headlines, narration text (Hebrew and English) and media slots. `SCRIPT.md` is generated from it and shows timings, word counts and every on-screen line. `DATA-SOURCES.md` lists the source of each number.

| # | Scene | Time | Type |
|---|---|---|---|
| 1 | Grew it | 0–6 s | footage |
| 2 | ...and dumped it | 6–12 s | footage |
| 3 | World: 1.31 bn tonnes lost | 12–20 s | data |
| 4 | Israel: 2.7 M tonnes, 39% | 20–27 s | data |
| 5 | Regions + USA | 27–35 s | data (bars) |
| 6 | Real case: Bangladesh potatoes | 35–43 s | data (bars) |
| 7 | FarmExc flow | 43–58 s | animation |
| 8 | Sold, not dumped | 58–64 s | footage |
| 9 | End card | 64–71 s | logo + CTA |

## Layout safety

Every text block is fitted to a fixed box: the font steps down, then wraps, up to a line limit. If text still does not fit, if two boxes overlap, or if a box leaves the title-safe area (5 % / 6 % margins), the render stops with `LAYOUT ERROR` naming the scene and block, so a long translation can never silently overflow.
