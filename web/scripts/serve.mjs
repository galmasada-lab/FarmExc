// Serves the static export (out/) the way Caddy does in production: exact files, directory
// index.html, the 404 page for anything else, and /api/* + /healthz proxied to farmexcd when
// FARMEXC_API is set (e.g. http://127.0.0.1:8080). Used by the Playwright tests.
import { createReadStream, readFileSync, statSync } from "node:fs";
import { createServer, request } from "node:http";
import { connect } from "node:net";
import { extname, join, normalize, resolve } from "node:path";

const root = resolve(process.argv[2] ?? "out");
const port = Number(process.env.PORT ?? 3100);
const api = process.env.FARMEXC_API ? new URL(process.env.FARMEXC_API) : null;

// The production Content-Security-Policy, read from the Caddy config so every Playwright test runs
// under exactly the policy the live site sends (a test fails if a page breaks under it).
const caddyCommon = readFileSync(new URL("../../deploy/caddy-common.caddy", import.meta.url), "utf8");
const CSP = /Content-Security-Policy "([^"]+)"/.exec(caddyCommon)?.[1];
if (!CSP) throw new Error("Content-Security-Policy not found in deploy/caddy-common.caddy");

const TYPES = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json",
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".ico": "image/x-icon",
  ".txt": "text/plain; charset=utf-8",
  ".woff2": "font/woff2",
  ".woff": "font/woff",
};

function file(p) {
  try {
    const st = statSync(p);
    if (st.isFile()) return p;
    if (st.isDirectory()) return file(join(p, "index.html"));
  } catch {}
  return null;
}

function send(res, status, path) {
  res.writeHead(status, {
    "Content-Type": TYPES[extname(path)] ?? "application/octet-stream",
    "X-FarmExc-Mode": "simulation",
    "Content-Security-Policy": CSP,
  });
  createReadStream(path).pipe(res);
}

const server = createServer((req, res) => {
  const url = new URL(req.url ?? "/", "http://localhost");
  if (api && (url.pathname.startsWith("/api/") || url.pathname === "/healthz")) {
    const up = request(
      { hostname: api.hostname, port: api.port, path: req.url, method: req.method, headers: req.headers },
      (r) => {
        res.writeHead(r.statusCode ?? 502, r.headers);
        r.pipe(res);
      },
    );
    up.on("error", () => {
      res.writeHead(502).end();
    });
    req.pipe(up);
    return;
  }
  const rel = normalize(decodeURIComponent(url.pathname)).replace(/^(\.\.[/\\])+/, "");
  const target = join(root, rel);
  if (!target.startsWith(root)) {
    res.writeHead(400).end();
    return;
  }
  // Directory URLs without a trailing slash redirect, like Caddy's file_server.
  try {
    if (statSync(target).isDirectory() && !url.pathname.endsWith("/")) {
      res.writeHead(308, { Location: url.pathname + "/" + url.search }).end();
      return;
    }
  } catch {}
  const found = file(target);
  if (found) return send(res, 200, found);
  send(res, 404, join(root, "404.html"));
});

// WebSocket upgrades (/api/v1/stream) are passed through to farmexcd byte for byte, as Caddy does.
server.on("upgrade", (req, sock, head) => {
  const url = new URL(req.url ?? "/", "http://localhost");
  if (!api || !url.pathname.startsWith("/api/")) {
    sock.end("HTTP/1.1 404 Not Found\r\n\r\n");
    return;
  }
  const up = connect(Number(api.port || 80), api.hostname, () => {
    const lines = [`${req.method} ${req.url} HTTP/1.1`];
    for (let i = 0; i < req.rawHeaders.length; i += 2) lines.push(`${req.rawHeaders[i]}: ${req.rawHeaders[i + 1]}`);
    up.write(lines.join("\r\n") + "\r\n\r\n");
    if (head?.length) up.write(head);
    up.pipe(sock);
    sock.pipe(up);
  });
  const done = () => {
    up.destroy();
    sock.destroy();
  };
  up.on("error", done);
  sock.on("error", done);
});

server.listen(port, "127.0.0.1", () => console.log(`serving ${root} on http://127.0.0.1:${port}`));
