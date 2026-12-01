# FarmExc

Global exchange for agricultural commodities: spot, futures, livestock, inputs and freight.

**Simulation mode:** all trading on this build uses paper money. See `ARCHITECTURE.md` decision D1.

- `ARCHITECTURE.md` — system design, contract specs, schemas
- `PROGRESS.md` — what is built, what is next
- `engine/` — matching engine (Go). Run `cd engine && go test ./...`
- `server/` — `farmexcd` exchange server (Go). Run `cd server && go test ./...`; start locally with
  `FARMEXC_JWT_SECRET=$(openssl rand -hex 32) FARMEXC_DATA=./data go run ./cmd/farmexcd`
