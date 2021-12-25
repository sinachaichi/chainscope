package store

// migrations run in order. Never edit one that was released.
var migrations = []string{
	`CREATE TABLE blocks (
		height          integer PRIMARY KEY,
		hash            text NOT NULL,
		prev_hash       text NOT NULL,
		time            timestamptz NOT NULL,
		interval_sec    bigint NOT NULL,
		size            bigint NOT NULL,
		difficulty      numeric NOT NULL,
		price           numeric NOT NULL,
		tx_count        integer NOT NULL,
		tx_volume       bigint NOT NULL,
		large_tx_count  integer NOT NULL,
		large_tx_value  bigint NOT NULL,
		fees            bigint NOT NULL,
		reward          bigint NOT NULL,
		issued          bigint NOT NULL,
		supply          bigint NOT NULL,
		senders         text[],
		receivers       text[],
		sender_count    integer NOT NULL,
		receiver_count  integer NOT NULL,
		active_count    integer NOT NULL,
		new_addresses   integer NOT NULL,
		realized_cap    numeric NOT NULL,
		thermo_cap      numeric NOT NULL,
		spent_sale      numeric NOT NULL,
		spent_cost      numeric NOT NULL,
		realized_profit numeric NOT NULL,
		realized_loss   numeric NOT NULL,
		coin_days       numeric NOT NULL,
		cohort_counts   bigint[] NOT NULL,
		cohort_supply   bigint[] NOT NULL
	);
	CREATE INDEX blocks_time_idx ON blocks (time, height);

	CREATE TABLE addresses (
		address      text PRIMARY KEY,
		balance      bigint NOT NULL,
		first_height integer
	);

	-- Changes of recent blocks, used to undo them after a reorg.
	CREATE TABLE block_undo (
		height    integer PRIMARY KEY REFERENCES blocks ON DELETE CASCADE,
		addresses text[] NOT NULL,
		changes   bigint[] NOT NULL,
		created   boolean[] NOT NULL
	);`,

	`CREATE TABLE series (
		frame  text NOT NULL,
		metric text NOT NULL,
		time   timestamptz NOT NULL,
		value  numeric NOT NULL,
		source text NOT NULL,
		PRIMARY KEY (frame, metric, time)
	);
	CREATE TABLE rollup_state (
		frame     text PRIMARY KEY,
		next_time timestamptz NOT NULL
	);`,

	`CREATE TABLE api_keys (
		id         bigserial PRIMARY KEY,
		name       text NOT NULL,
		key_hash   bytea NOT NULL UNIQUE,
		created_at timestamptz NOT NULL DEFAULT now(),
		revoked_at timestamptz
	);`,

	`CREATE TABLE wallet_tags (
		address text PRIMARY KEY,
		tag     text NOT NULL
	);`,

	`ALTER TABLE series ADD COLUMN asset text NOT NULL DEFAULT 'btc';
	ALTER TABLE series ALTER COLUMN asset DROP DEFAULT;
	ALTER TABLE series DROP CONSTRAINT series_pkey;
	ALTER TABLE series ADD PRIMARY KEY (asset, frame, metric, time);
	ALTER TABLE rollup_state ADD COLUMN asset text NOT NULL DEFAULT 'btc';
	ALTER TABLE rollup_state ALTER COLUMN asset DROP DEFAULT;
	ALTER TABLE rollup_state DROP CONSTRAINT rollup_state_pkey;
	ALTER TABLE rollup_state ADD PRIMARY KEY (asset, frame);`,

	`CREATE TABLE eth_blocks (
		height          integer PRIMARY KEY,
		hash            text NOT NULL,
		prev_hash       text NOT NULL,
		time            timestamptz NOT NULL,
		interval_sec    bigint NOT NULL,
		size            bigint NOT NULL,
		difficulty      numeric NOT NULL,
		price           numeric NOT NULL,
		tx_count        integer NOT NULL,
		failed_txs      integer NOT NULL,
		creations       integer NOT NULL,
		token_transfers integer NOT NULL,
		volume          numeric NOT NULL,
		large_tx_count  integer NOT NULL,
		large_tx_value  numeric NOT NULL,
		gas_used        bigint NOT NULL,
		gas_limit       bigint NOT NULL,
		base_fee        numeric NOT NULL,
		fees            numeric NOT NULL,
		burned          numeric NOT NULL,
		issued          numeric NOT NULL,
		uncles          integer NOT NULL,
		supply          numeric NOT NULL,
		senders         text[],
		receivers       text[],
		sender_count    integer NOT NULL,
		receiver_count  integer NOT NULL,
		active_count    integer NOT NULL,
		new_addresses   integer NOT NULL,
		thermo_cap      numeric NOT NULL,
		cohort_counts   bigint[] NOT NULL,
		cohort_supply   numeric[] NOT NULL
	);
	CREATE INDEX eth_blocks_time_idx ON eth_blocks (time, height);
	CREATE TABLE eth_addresses (
		address text PRIMARY KEY,
		balance numeric NOT NULL
	);
	CREATE TABLE eth_block_undo (
		height    integer PRIMARY KEY REFERENCES eth_blocks ON DELETE CASCADE,
		addresses text[] NOT NULL,
		balances  numeric[] NOT NULL,
		known     boolean[] NOT NULL
	);`,
}
