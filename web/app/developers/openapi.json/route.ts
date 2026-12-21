import { openApi } from "@/lib/openapi";

// The buyer API's OpenAPI 3.1 description, written to out/developers/openapi.json at build time.
export const dynamic = "force-static";

export function GET() {
  return Response.json(openApi());
}
