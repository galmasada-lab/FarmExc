import { call, type Fetch } from "./api";

// The buyer API: the endpoints a buyer's or trader's own system uses, described as OpenAPI 3.1
// (served at /developers/openapi.json and listed on /developers/). A unit test checks every path
// here is a real route in server/internal/api.

export interface Endpoint {
  method: "GET" | "POST";
  path: string;
  summary: string;
  group: string;
  /** "public" needs no key; "read" works with a read or trade key; "trade" needs a trade key. */
  access: "public" | "read" | "trade";
  params?: { name: string; in: "query" | "path"; description: string; required?: boolean }[];
}

const id = (name: string, description: string) => ({ name, in: "path" as const, description, required: true });
const q = (name: string, description: string, required = false) => ({ name, in: "query" as const, description, required });

export const ENDPOINTS: Endpoint[] = [
  { group: "Offer board", method: "GET", path: "/api/v1/board/listings", access: "public", summary: "Open offers to sell and requests to buy, newest first.", params: [q("side", "sell or buy"), q("fao", "FAOSTAT item code"), q("country", "ISO 3166 alpha-2"), q("forward", "yes (pre-harvest only) or no"), q("limit", "1-200, default 100")] },
  { group: "Offer board", method: "GET", path: "/api/v1/board/listings/{id}", access: "public", summary: "One listing with its full deal card.", params: [id("id", "Listing id")] },
  { group: "Offer board", method: "GET", path: "/api/v1/board/quality", access: "public", summary: "Quality parameters, grades, Incoterms and packaging for a product (?fao=) or every group.", params: [q("fao", "FAOSTAT item code")] },
  { group: "Offer board", method: "POST", path: "/api/v1/board/listings", access: "trade", summary: "List an offer or a purchase request with its deal card." },
  { group: "Offer board", method: "POST", path: "/api/v1/board/listings/{id}/bids", access: "trade", summary: "Bid on a listing, or counter in your negotiation thread.", params: [id("id", "Listing id")] },
  { group: "Offer board", method: "POST", path: "/api/v1/board/bids/{id}/{action}", access: "trade", summary: "accept, reject or withdraw a bid; accepting makes a deal with escrow.", params: [id("id", "Bid id"), id("action", "accept, reject or withdraw")] },
  { group: "Offer board", method: "GET", path: "/api/v1/board/mine", access: "read", summary: "Your listings, bids and deals." },
  { group: "Deals and documents", method: "GET", path: "/api/v1/deals", access: "read", summary: "Your deal escrows and their status." },
  { group: "Deals and documents", method: "GET", path: "/api/v1/deals/{id}/documents", access: "read", summary: "Trade documents a deal waits for, and their status.", params: [id("id", "Deal escrow id")] },
  { group: "Deals and documents", method: "GET", path: "/api/v1/trade-docs/requirements", access: "public", summary: "Documents a lane needs (origin, destination, product).", params: [q("origin", "ISO alpha-2", true), q("destination", "ISO alpha-2", true), q("product", "FAOSTAT item code", true)] },
  { group: "Deals and documents", method: "GET", path: "/api/v1/suppliers/{account}", access: "public", summary: "A supplier's verification, sanctions screening and track record.", params: [id("account", "Supplier account")] },
  { group: "Prices", method: "GET", path: "/api/v1/fx", access: "public", summary: "Daily exchange rates per US dollar, and each country's currency." },
  { group: "Prices", method: "GET", path: "/api/v1/farmgate", access: "public", summary: "Farm-gate net price for a product in a country.", params: [q("fao", "FAOSTAT item code", true), q("country", "ISO alpha-2", true)] },
  { group: "Prices", method: "GET", path: "/api/v1/official/prices", access: "public", summary: "Latest official reference and market prices (FAO, WFP, World Bank, USDA and national sources)." },
  { group: "Prices", method: "GET", path: "/api/v1/products/{item}", access: "public", summary: "A product's production, trade and price figures from FAOSTAT.", params: [id("item", "Product slug or FAOSTAT code")] },
  { group: "Surplus (No Harvest Wasted)", method: "GET", path: "/api/v1/rescue/exchange-board", access: "public", summary: "Surplus lots listed for quick sale before they spoil." },
  { group: "Land and inputs", method: "GET", path: "/api/v1/land/listings", access: "public", summary: "Land for sale or lease and farms seeking investors.", params: [q("kind", "sale, lease or partnership"), q("country", "ISO alpha-2"), q("fao", "suits this crop"), q("minHaE1", "minimum area in tenths of a hectare")] },
  { group: "Land and inputs", method: "GET", path: "/api/v1/inputs/offers", access: "public", summary: "Seed, fertiliser, feed and services from suppliers.", params: [q("category", "input category"), q("country", "delivered in (ISO alpha-2)")] },
  { group: "Land and inputs", method: "GET", path: "/api/v1/finance/requests", access: "public", summary: "Open input credit requests." },
  { group: "Account", method: "GET", path: "/api/v1/account", access: "read", summary: "Your paper-money balance and positions." },
];

const ACCESS_TEXT: Record<Endpoint["access"], string> = {
  public: "No key needed.",
  read: "Needs a read or trade API key.",
  trade: "Needs a trade API key.",
};

/** The OpenAPI 3.1 document for ENDPOINTS. */
export function openApi(): Record<string, unknown> {
  const paths: Record<string, Record<string, unknown>> = {};
  for (const e of ENDPOINTS) {
    paths[e.path] ??= {};
    paths[e.path]![e.method.toLowerCase()] = {
      tags: [e.group],
      summary: e.summary,
      description: `${ACCESS_TEXT[e.access]} Replies are {"mode":"simulation","data":…} or {"mode":"simulation","error":"…"}.`,
      ...(e.params?.length ? { parameters: e.params.map((p) => ({ name: p.name, in: p.in, required: p.in === "path" || !!p.required, description: p.description, schema: { type: "string" } })) } : {}),
      ...(e.method === "POST" ? { requestBody: { required: true, content: { "application/json": { schema: { type: "object" } } } } } : {}),
      ...(e.access === "public" ? {} : { security: [{ apiKey: [] }] }),
      responses: {
        "200": { description: "OK", content: { "application/json": { schema: { $ref: "#/components/schemas/Envelope" } } } },
        ...(e.access === "public" ? {} : { "401": { description: "Missing, invalid or revoked key" }, "403": { description: "Read key used for a write, or not allowed for this account" } }),
        "429": { description: "Too many requests from this address; retry after the Retry-After header" },
      },
    };
  }
  return {
    openapi: "3.1.0",
    info: {
      title: "FarmExc buyer API",
      version: "0.1",
      description:
        "Simulation mode: every reply is marked \"mode\":\"simulation\" and no goods or money move. Money is integer minor units of the stated currency; quantities are integer kilograms; prices per tonne.",
    },
    servers: [{ url: "https://www.farmexc.com" }],
    components: {
      securitySchemes: { apiKey: { type: "http", scheme: "bearer", description: "Authorization: Bearer fxk_… (make keys on /developers/ while signed in)" } },
      schemas: {
        Envelope: {
          type: "object",
          required: ["mode"],
          properties: { mode: { const: "simulation" }, data: {}, error: { type: "string" } },
        },
      },
    },
    paths,
  };
}

// --- key management (api/apikeys.go) ---

export interface ApiKey {
  id: string;
  name: string;
  scope: "read" | "trade";
  hint: string;
  createdMs: number;
  lastUsedMs?: number;
  revokedMs?: number;
}

export const listKeys = (token: string, f?: Fetch) => call<ApiKey[]>("/api/v1/apikeys", { token }, f);
export const createKey = (token: string, name: string, scope: "read" | "trade", f?: Fetch) =>
  call<ApiKey & { key: string }>("/api/v1/apikeys", { method: "POST", token, body: JSON.stringify({ name, scope }) }, f);
export const revokeKey = (token: string, id: string, f?: Fetch) =>
  call<ApiKey>(`/api/v1/apikeys/${encodeURIComponent(id)}/revoke`, { method: "POST", token }, f);
