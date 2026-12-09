#!/usr/bin/env python3
"""Synthesise a soft, royalty-free background bed (no samples, no licences).

Warm pad + gentle plucked arpeggio + soft low pulse, Am-F-C-G at 84 bpm,
with a simple stereo reverb. Output: 48 kHz stereo WAV.
Usage: python3 engine/music.py OUT.wav SECONDS
"""
from __future__ import annotations

import sys
import wave

import numpy as np

SR = 48000


def note(n):  # MIDI -> Hz
    return 440.0 * 2 ** ((n - 69) / 12)


def pad(freqs, dur):
    t = np.arange(int(dur * SR)) / SR
    out = np.zeros_like(t)
    for f in freqs:
        for det in (-0.12, 0.0, 0.12):  # light chorus
            ff = f * 2 ** (det / 12)
            out += np.sin(2 * np.pi * ff * t) + 0.25 * np.sin(4 * np.pi * ff * t + 0.3)
    env = np.minimum(1, t / 1.2) * np.minimum(1, (dur - t) / 1.2)
    return out * env / (len(freqs) * 4)


def pluck(f, dur):
    t = np.arange(int(dur * SR)) / SR
    tone = np.sin(2 * np.pi * f * t) + 0.35 * np.sin(4 * np.pi * f * t) + 0.12 * np.sin(6 * np.pi * f * t)
    return tone * np.exp(-t * 4.5) * np.minimum(1, t / 0.005)


def reverb(x, mix=0.28):
    y = x.copy()
    for d, g in ((0.031, .5), (0.047, .45), (0.071, .4), (0.113, .33), (0.167, .27), (0.241, .2)):
        k = int(d * SR)
        z = np.zeros_like(x)
        z[k:] = x[:-k] * g
        y += z
    return (1 - mix) * x + mix * y / 2.5


def build(seconds: float) -> np.ndarray:
    bpm = 84
    beat = 60 / bpm
    bar = 4 * beat
    chords = [(57, 60, 64), (53, 57, 60), (48, 52, 55), (55, 59, 62)]  # Am F C G
    n = int(seconds * SR) + SR
    L = np.zeros(n)
    R = np.zeros(n)
    t0, k = 0.0, 0
    while t0 < seconds:
        ch = chords[k % 4]
        i = int(t0 * SR)
        p = pad([note(m) for m in ch] + [note(ch[0] - 12)], bar + 1.0)
        seg = slice(i, min(n, i + len(p)))
        L[seg] += 0.55 * p[: seg.stop - seg.start]
        R[seg] += 0.55 * p[: seg.stop - seg.start]
        arp = [ch[0] + 12, ch[1] + 12, ch[2] + 12, ch[1] + 12, ch[0] + 24, ch[2] + 12, ch[1] + 12, ch[2] + 12]
        for j, m in enumerate(arp):  # eighth notes
            s = int((t0 + j * beat / 2) * SR)
            pl = pluck(note(m), 1.6) * 0.16
            e = min(n, s + len(pl))
            if e <= s:
                continue
            pan = 0.5 + 0.3 * np.sin(j)
            L[s:e] += pl[: e - s] * (1 - pan)
            R[s:e] += pl[: e - s] * pan
        for j in range(4):  # soft low pulse on each beat
            s = int((t0 + j * beat) * SR)
            pl = pluck(note(ch[0] - 24), 0.9) * 0.22
            e = min(n, s + len(pl))
            if e <= s:
                continue
            L[s:e] += pl[: e - s]
            R[s:e] += pl[: e - s]
        t0 += bar
        k += 1
    L, R = reverb(L), reverb(R, 0.34)
    st = np.stack([L, R], 1)[: int(seconds * SR)]
    fade = int(3 * SR)
    st[:SR] *= np.linspace(0, 1, SR)[:, None]
    st[-fade:] *= np.linspace(1, 0, fade)[:, None]
    return st / (np.abs(st).max() + 1e-9) * 0.8


def main():
    out, seconds = sys.argv[1], float(sys.argv[2])
    st = build(seconds)
    pcm = (st * 32767).astype("<i2")
    with wave.open(out, "wb") as w:
        w.setnchannels(2)
        w.setsampwidth(2)
        w.setframerate(SR)
        w.writeframes(pcm.tobytes())


if __name__ == "__main__":
    main()
