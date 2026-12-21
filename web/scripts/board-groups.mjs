// Writes server/internal/board/groups.go (FAO item code → catalogue group and English name) from
// the catalogue, so the server checks a listing's quality fields against the same groups the site
// shows. Run from web/: node scripts/board-groups.mjs && gofmt -w ../server/internal/board/groups.go.
// A Go test fails if the two drift apart.
import { readFileSync, writeFileSync } from "node:fs";

const c = JSON.parse(readFileSync("data/products/catalogue.json", "utf8"));
let s =
  "// Code generated from web/data/products/catalogue.json by web/scripts/board-groups.mjs; DO NOT EDIT.\n\npackage board\n\n// catalogue maps every FAOSTAT item code in the FarmExc catalogue to its page group and English name.\nvar catalogue = map[int]product{\n";
for (const i of [...c.items].sort((a, b) => a.code - b.code)) s += `\t${i.code}: {${JSON.stringify(i.group)}, ${JSON.stringify(i.names.en)}},\n`;
s += "}\n";
writeFileSync("../server/internal/board/groups.go", s);
