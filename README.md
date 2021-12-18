# Chainscope

On-chain Bitcoin analytics in Go, in the spirit of Glassnode. Chainscope reads
the chain from a [Blockbook](https://github.com/trezor/blockbook) node, computes
more than 60 metrics itself and serves them over a REST API and a WebSocket.

## Features

- **Metrics** per block, hour, 4 hours and day:
  - market: price, market cap, realized cap, thermo cap, MVRV, NVT
  - mining: difficulty, hash rate, rewards, miner revenue, Puell multiple
  - network: transactions, volume, fees, block size, large transactions
  - addresses: active, sending, receiving, new, and counts by balance (0.01 to 10k BTC)
  - supply: mined coins, supply held by balance band, stock to flow, coin days destroyed
  - profitability: SOPR, NUPL, realized profit and loss
- **Live events**: new blocks, prices and whale transactions with wallet tags.
- **Explorer**: blocks, transactions, addresses, balances and unspent outputs.
- **History**: import from the Glassnode API or its CSV files.
- **Operations**: reorg handling, API keys, Prometheus metrics, JSON logs, OpenAPI docs.

## How it works

```
             REST                        +-----------+
Blockbook ---------> chainscope sync --> | Postgres  | --> chainscope serve --> clients
    |                                    +-----------+            ^
    |  WebSocket                         +-----------+            |
    +--------------> chainscope relay -> |   Redis   | -----------+
                                         +-----------+
```

| Package              | Role                                                        |
|----------------------|-------------------------------------------------------------|
| `internal/chain`     | Bitcoin rules: supply, address cohorts, block processing    |
| `internal/blockbook` | Node client, reads full blocks with the origin of each input |
| `internal/ingest`    | Follows the chain one block at a time and undoes reorgs     |
| `internal/metric`    | Metric catalog and the formulas                             |
| `internal/rollup`    | Builds the hour, 4 hour and day series                      |
| `internal/store`     | PostgreSQL storage and migrations                           |
| `internal/stream`    | Node events, Redis bus and WebSocket hub                    |
| `internal/api`       | HTTP API and OpenAPI document                               |
| `internal/glassnode` | History import                                              |

The balance of every address is kept in a ledger in Postgres, so the address
metrics need no extra node calls. Each block is saved in one transaction with
undo data for the last 100 blocks.

## Quick start

You need Docker and a synced Bitcoin Blockbook node.

```bash
export BLOCKBOOK_URL=http://my-node:9130
export BLOCKBOOK_WS_URL=ws://my-node:9130/websocket
docker-compose up -d --build
docker-compose run --rm api key -name me
curl -H "Authorization: Api-Key <key>" "localhost:7070/bitcoin/api/mvrv?time_frame=day"
```

The API docs are at <http://localhost:7070/docs>. All settings are in
[.env.example](.env.example).

## Where to start the sync

By default the sync starts at the genesis block, which is exact but takes long.
To start later, put the state after a known block in a file like
[examples/baseline.json](examples/baseline.json) and run this before `sync`:

```bash
chainscope baseline -file baseline.json
```

`counts` are the addresses with more than 0, then at least 0.01, 0.1, 1, 10,
100, 1k and 10k BTC. `supply` is the satoshi held in the bands that start at 0,
0.001, 0.01, 0.1, 1, 10, 100, 1k, 10k and 100k BTC. The metrics are only as
good as these numbers.

## Commands

| Command    | Use                                                    |
|------------|--------------------------------------------------------|
| `serve`    | HTTP and WebSocket API                                 |
| `sync`     | follow the chain and build the series (run only one)   |
| `relay`    | send live node events to Redis (run only one)          |
| `migrate`  | create or update the schema                            |
| `baseline` | start from a known block                               |
| `backfill` | `-metrics mvrv,nvt -frame day`, from the Glassnode API |
| `import`   | `-metric mvrv -frame hour -file mvrv.csv`              |
| `tags`     | `-file wallets.csv` with `address,tag`                 |
| `key`      | `-name web`, add `-revoke` to disable                  |

Imported history never replaces a value computed from the chain.

## API

`GET /bitcoin/api/{metric}` returns `[{"time": "...", "value": "..."}]`.

| Parameter     | Values                                          |
|---------------|-------------------------------------------------|
| `time_frame`  | `10min` (one point per block), `hour`, `4hour`, `day` |
| `time_after`  | first time, as `2021-10-18` or RFC 3339         |
| `time_before` | last time                                       |
| `ordering`    | `time` or `-time`                               |
| `limit`       | 10000 by default, at most 100000                |
| `format`      | `json` or `csv`                                 |

- `GET /bitcoin/api/metrics` lists every metric with its unit. No key is needed.
- `GET /bitcoin/api_test/{metric}` is the free tier: daily data older than a year.
- A point is labelled with the start of its period, in UTC. Amounts are in BTC.
- Explorer responses come from the node and are in satoshi.

### WebSocket

Connect to `/ws/` and send `{"method": "subscribeNewTransaction"}`. The other
methods are `subscribeNewBlock` and `subscribeFiatRates`, and each has an
`unsubscribe` form. A transaction is sent when it moves at least
`WHALE_MIN_BTC` or touches a tagged wallet.

## Development

```bash
make build
make test
```

Set `TEST_DATABASE_URL` to an empty database to include the store tests. They
clear it.
