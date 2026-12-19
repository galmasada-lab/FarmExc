#!/usr/bin/env python3
"""Builds data/products/catalogue.json, the product catalogue behind /products/.

Inputs:
  data/products/items.psv   FarmExc slugs, groups and names in 7 languages (edited by hand)
  the FAOSTAT QCL bulk zip  official item names and CPC codes, and which countries produced each
                            item since 2020 (FAO, CC BY 4.0)

Usage: python3 -I scripts/catalogue.py "Production_Crops_Livestock_E_All_Data_(Normalized).zip"
(download it from https://bulks-faostat.fao.org/production/). No numbers are copied: for each item
the catalogue keeps only the ISO codes of the producing countries, largest producer first, so the
static pages can link to every product x country page. Figures are read live from the API.
"""
import csv, io, json, os, sys, zipfile

HERE = os.path.dirname(os.path.abspath(__file__))
DATA = os.path.join(HERE, "..", "data", "products")
LANGS = ["en", "fr", "es", "pt", "sw", "he", "ar"]
MEASURES = {"5510": 1, "5111": 1, "5112": 1000, "5114": 1}  # production, then live animals


def main(zpath):
    import pycountry  # ISO 3166 numeric (= UN M49) to alpha-2

    m49 = {int(c.numeric): c.alpha_2 for c in pycountry.countries}
    items = []
    for line in open(os.path.join(DATA, "items.psv"), encoding="utf-8"):
        if not line.strip() or line.startswith("#"):
            continue
        code, slug, group, *names = line.rstrip("\n").split("|")
        assert len(names) == len(LANGS), line
        items.append({"code": int(code), "slug": slug, "group": group, "names": dict(zip(LANGS, names))})
    z = zipfile.ZipFile(zpath)
    name = lambda part: next(n for n in z.namelist() if part in n)
    fao = {}
    for r in csv.DictReader(io.TextIOWrapper(z.open(name("ItemCodes")), encoding="utf-8")):
        if r["Item Code"].isdigit():
            fao[int(r["Item Code"])] = (r["Item"], r["CPC Code"].lstrip("'"))
    latest = {}  # (item, country) -> (year, value)
    for r in csv.DictReader(io.TextIOWrapper(z.open(name("All_Data")), encoding="utf-8", errors="replace")):
        mul = MEASURES.get(r["Element Code"])
        if mul is None or int(r["Year"]) < 2020 or not r["Value"]:
            continue
        cc = m49.get(int(r["Area Code (M49)"].lstrip("'"))) if int(r["Area Code"]) < 5000 else None
        v = float(r["Value"]) * mul
        if not cc or v <= 0:
            continue
        k = (int(r["Item Code"]), cc, r["Element Code"] == "5510")
        y = int(r["Year"])
        if k not in latest or latest[k][0] < y:
            latest[k] = (y, v)
    by = {}
    for (item, cc, prod), (y, v) in latest.items():
        by.setdefault(item, {}).setdefault(prod, []).append((v, cc))
    out = []
    for it in items:
        off, cpc = fao[it["code"]]
        groups = by.get(it["code"], {})
        ranked = groups.get(True) or groups.get(False) or []
        it["fao"] = off
        it["cpc"] = cpc
        it["animals"] = True not in groups
        it["countries"] = [cc for _, cc in sorted(ranked, key=lambda x: (-x[0], x[1]))]
        assert it["countries"], it["slug"]
        out.append(it)
    with open(os.path.join(DATA, "catalogue.json"), "w", encoding="utf-8") as f:
        json.dump({"source": "FAO. FAOSTAT, Production: Crops and livestock products (CC BY 4.0)", "items": out}, f, ensure_ascii=False, separators=(",", ":"))
    print(len(out), "items,", sum(len(i["countries"]) for i in out), "product x country pairs")


if __name__ == "__main__":
    main(sys.argv[1])
