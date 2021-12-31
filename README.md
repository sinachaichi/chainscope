# Chainscope

On-chain analytics for Bitcoin and Ethereum in Go, in the spirit of Glassnode.
Chainscope reads each chain from a [Blockbook](https://github.com/trezor/blockbook)
node, computes more than 60 metrics per coin itself and serves them over a REST
API and a WebSocket.

## Features

- **Bitcoin metrics** per block, hour, 4 hours and day:
  - market: price, market cap, realized cap, thermo cap, MVRV, NVT
  - mining: difficulty, hash rate, rewards, miner revenue, Puell multiple
  - network: transactions, volume, fees, block size, large transactions
  - addresses: active, sending, receiving, new, and counts by balance (0.01 to 10k BTC)
  - supply: mined coins, supply held by balance band, stock to flow, coin days destroyed
  - profitability: SOPR, NUPL, realized profit and loss
- **Ethereum metrics** for the same periods:
  - market: price, market cap, thermo cap, NVT
  - mining: difficulty, hash rate, miner revenue, uncles, Puell multiple
  - gas: gas used, gas price, base fee, burned fees, fees
  - network: transactions, failed transactions, volume, token transfers, new contracts
  - addresses and supply: active and new addresses, balance groups (with 32 ETH), net issuance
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
| `internal/ethereum`  | Ethereum rules, node access and metrics                     |
| `internal/ingest`    | Follows each chain one block at a time and undoes reorgs    |
| `internal/metric`    | Metric catalog and the formulas                             |
| `internal/rollup`    | Builds the hour, 4 hour and day series                      |
| `internal/store`     | PostgreSQL storage and migrations                           |
| `internal/stream`    | Node events, Redis bus and WebSocket hub                    |
| `internal/api`       | HTTP API and OpenAPI document                               |
| `internal/glassnode` | History import                                              |

The balance of every address is kept in a ledger in Postgres, so the Bitcoin
address metrics need no extra node calls. Each block is saved in one transaction with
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

## Ethereum

Ethereum is off until its settings are set. It needs an Ethereum Blockbook and
the JSON-RPC address of the node behind it:

```bash
export ETH_BLOCKBOOK_URL=http://my-node:9136
export ETH_BLOCKBOOK_WS_URL=ws://my-node:9136/websocket
export ETH_RPC_URL=http://my-node:8545
docker-compose --profile ethereum up -d --build
curl -H "Authorization: Api-Key <key>" "localhost:7070/ethereum/api/base_fee_avg?time_frame=day"
```

- `sync -asset eth` and `relay -asset eth` run next to the Bitcoin ones.
- Balances are read from the node, because contracts move ether inside a
  transaction. `ETH_TRACE=true` finds these transfers and needs the `debug` API
  of Geth. Without it, a balance is corrected when the address is next active.
- A sync from genesis needs an archive node. A recent baseline only needs the
  state of the latest blocks.
- Genesis accounts are counted from their first activity.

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

For Ethereum use [examples/baseline-eth.json](examples/baseline-eth.json) and
`-asset eth`. Its amounts are in ether, and `counts` has one more group, at
least 32, between 10 and 100.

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

`sync`, `relay`, `baseline`, `backfill` and `import` work on Bitcoin. Add
`-asset eth` for Ethereum.

Imported history never replaces a value computed from the chain.

## API

`GET /bitcoin/api/{metric}` returns `[{"time": "...", "value": "..."}]`. Every path
also exists under `/ethereum/api`, except `utxos`.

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
- A point is labelled with the start of its period, in UTC. Amounts are in BTC or ETH.
- Explorer responses come from the node and are in satoshi or wei.

### WebSocket

Connect to `/ws/` and send `{"method": "subscribeNewTransaction"}`. The other
methods are `subscribeNewBlock` and `subscribeFiatRates`, and each has an
`unsubscribe` form. Add `"params": {"asset": "eth"}` for Ethereum. A transaction is sent when it moves at least
`WHALE_MIN_BTC` or `WHALE_MIN_ETH`, or touches a tagged wallet.

## History

Chainscope started as a Python project: Django REST Framework for the API,
Celery for the periodic jobs and Django Channels for the live events.

Python became the limit as the work grew, mainly because of the GIL. Only one
thread of a process can run Python code at a time, so decoding blocks and
computing metrics could not use all CPU cores from threads. The way around it
was more worker processes, which costs memory and adds moving parts.

The project was continued in Go for these reasons:

- goroutines run on all cores and share memory inside one process
- reading many blocks, inputs and balances at once is simple and cheap
- the API, the sync and the relay are one small binary with no runtime to install
- static types catch mistakes in the amounts and formulas early

The move was a rewrite, not a port. The idea and the metrics stayed, and the
storage, the sync and the formulas were designed again.

## Development

```bash
make build
make test
```

Set `TEST_DATABASE_URL` to an empty database to include the store tests. They
clear it.
