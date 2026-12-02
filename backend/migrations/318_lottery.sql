-- 抽奖使用独立台账，赠金、手工次数和碎片不进入充值或返利链路。
CREATE TABLE IF NOT EXISTS lottery_config (
    id SMALLINT PRIMARY KEY CHECK (id = 1),
    version BIGINT NOT NULL CHECK (version > 0),
    config JSONB NOT NULL,
    updated_by BIGINT REFERENCES users(id),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
INSERT INTO lottery_config(id, version, config) VALUES (1, 1,
'{"version":1,"enabled":false,"title":"幸运抽奖","starts_at":null,"ends_at":null,"recharge_basis":"lifetime","threshold_cny":50,"rules":"累计有效充值每满50元获得一次抽奖机会","rules_locked":false,"fragment_rule":{"version":1,"enabled":false,"required":20,"balance":1},"prizes":[{"id":"none","name":"谢谢参与","type":"none","amount":0,"group_id":null,"group_name":"","days":0,"fragment_count":0,"description":"","probability":100,"stock":null,"enabled":true,"display_only":false}]}')
ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS lottery_config_history (
    version BIGINT PRIMARY KEY,
    config JSONB NOT NULL,
    operator_id BIGINT REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS lottery_accounts (
    user_id BIGINT PRIMARY KEY REFERENCES users(id),
    granted_chances BIGINT NOT NULL DEFAULT 0 CHECK (granted_chances >= 0),
    used_chances BIGINT NOT NULL DEFAULT 0 CHECK (used_chances >= 0),
    fragments BIGINT NOT NULL DEFAULT 0 CHECK (fragments >= 0),
    exchanged_balance NUMERIC(20,8) NOT NULL DEFAULT 0 CHECK (exchanged_balance >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS lottery_prize_inventory (
    prize_id VARCHAR(100) PRIMARY KEY,
    stock BIGINT CHECK (stock IS NULL OR stock >= 0),
    awarded BIGINT NOT NULL DEFAULT 0 CHECK (awarded >= 0),
    CHECK (stock IS NULL OR awarded <= stock)
);
INSERT INTO lottery_prize_inventory(prize_id,stock) VALUES ('none',NULL) ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS lottery_operations (
    id VARCHAR(64) PRIMARY KEY,
    kind VARCHAR(30) NOT NULL,
    actor_id BIGINT NOT NULL REFERENCES users(id),
    key_hash VARCHAR(64) NOT NULL,
    request_hash VARCHAR(64) NOT NULL,
    result JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(kind,actor_id,key_hash)
);

CREATE TABLE IF NOT EXISTS lottery_draws (
    id BIGSERIAL PRIMARY KEY,
    batch_id VARCHAR(64) NOT NULL REFERENCES lottery_operations(id),
    ordinal SMALLINT NOT NULL CHECK (ordinal BETWEEN 0 AND 9),
    user_id BIGINT NOT NULL REFERENCES users(id),
    masked_account VARCHAR(320) NOT NULL,
    prize JSONB NOT NULL,
    won BOOLEAN NOT NULL,
    status VARCHAR(20) NOT NULL CHECK (status IN ('pending','fulfilled','none')),
    error VARCHAR(500) NOT NULL DEFAULT '',
    config_version BIGINT NOT NULL,
    fulfilled_by BIGINT REFERENCES users(id),
    fulfilled_at TIMESTAMPTZ,
    drawn_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(batch_id,ordinal)
);
CREATE INDEX IF NOT EXISTS lottery_draws_user_created_idx ON lottery_draws(user_id,id DESC);
CREATE INDEX IF NOT EXISTS lottery_draws_winners_idx ON lottery_draws(id DESC) WHERE won;

CREATE TABLE IF NOT EXISTS lottery_grants (
    id BIGSERIAL PRIMARY KEY,
    operation_id VARCHAR(64) NOT NULL UNIQUE REFERENCES lottery_operations(id),
    user_id BIGINT NOT NULL REFERENCES users(id),
    masked_account VARCHAR(320) NOT NULL,
    count BIGINT NOT NULL CHECK (count BETWEEN 1 AND 10000),
    reason VARCHAR(200) NOT NULL,
    operator_id BIGINT NOT NULL REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS lottery_grants_user_idx ON lottery_grants(user_id,id DESC);

CREATE TABLE IF NOT EXISTS lottery_exchanges (
    id BIGSERIAL PRIMARY KEY,
    operation_id VARCHAR(64) NOT NULL UNIQUE REFERENCES lottery_operations(id),
    user_id BIGINT NOT NULL REFERENCES users(id),
    masked_account VARCHAR(320) NOT NULL,
    fragments BIGINT NOT NULL CHECK (fragments > 0),
    balance NUMERIC(20,8) NOT NULL CHECK (balance > 0),
    rule_version BIGINT NOT NULL,
    status VARCHAR(20) NOT NULL CHECK (status IN ('pending','fulfilled')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS lottery_exchanges_user_idx ON lottery_exchanges(user_id,id DESC);

CREATE TABLE IF NOT EXISTS lottery_wallet_entries (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    source VARCHAR(100) NOT NULL UNIQUE,
    delta BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
