# AGP utils

Small helper utilities for the [AGP (Agent Governance Plane)](https://github.com/getraksha/agp) demo MCP servers.

| Utility | Purpose |
|---|---|
| [`create-car-reservations-mock-db`](#create-car-reservations-mock-db) | Generate the mock SQLite database used by the `car-db-ops` demo MCP server |

## Prerequisites

- **Go 1.25+** (pure-Go SQLite — no CGO toolchain required)

## create-car-reservations-mock-db

Creates a SQLite database of **synthetic** car-rental data — `customers`, `reservations`, and `payments` — for the [`car-db-ops`](https://github.com/getraksha/agp-pub-mcp-servers) demo server to operate on. `car-db-ops` reads an existing database and refuses to start without one, so run this first.

### Usage

```sh
# Run directly with Go (no clone needed)
go run github.com/getraksha/agp-utils/create-car-reservations-mock-db@latest -rows 1000

# Or from a clone
cd create-car-reservations-mock-db && go run . -rows 1000
```

No Go? Download a prebuilt binary for your OS/arch from the [latest release](https://github.com/getraksha/agp-utils/releases/latest), extract it, and run `./create-car-reservations-mock-db -rows 1000` (use `--version` to check the build).

By default it writes to **`~/agp-demo-data/databases/car_reservations.db`** — the same path `car-db-ops` reads from — so the two line up with no configuration.

### Flags

| Flag | Default | Purpose |
|---|---|---|
| `-path` | `~/agp-demo-data/databases/car_reservations.db` (or `$CAR_DB_OPS_PATH`) | Database file to create |
| `-rows` | `1000` | Number of mock reservations to generate |
| `-force` | `false` | Reset the demo tables in place if the file already exists |

To use a custom location, set `CAR_DB_OPS_PATH` (honored by both this generator and `car-db-ops`) or pass `-path` explicitly.

### What it generates

A small relational schema with one payment per reservation per customer:

- **customers** — `customer_id`, name, email, phone, `created_at`
- **reservations** — `reservation_id`, customer, pickup/dropoff location and time, vehicle class/model, license plate, daily rate, total days, status, timestamps
- **payments** — `payment_id`, reservation, `payment_last4`, amount, currency, `paid_at`

All values are synthetic: emails use the reserved `@example.test` domain, phones use the fictional `+1-555-…` range, payments store only a mock last-four, and generation uses a fixed RNG seed (deterministic output). There is no real personal data.

## License

[Apache License 2.0](./LICENSE).
