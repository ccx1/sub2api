-- 余额换次数只记录消费与额外次数，不进入充值、返利或管理员赠送台账。
CREATE TABLE IF NOT EXISTS lottery_chance_purchases (
    id BIGSERIAL PRIMARY KEY,
    operation_id VARCHAR(64) NOT NULL UNIQUE REFERENCES lottery_operations(id),
    user_id BIGINT NOT NULL REFERENCES users(id),
    option_id VARCHAR(100) NOT NULL,
    count SMALLINT NOT NULL CHECK (count BETWEEN 1 AND 10000),
    unit_price NUMERIC(20,8) NOT NULL DEFAULT 0 CHECK (unit_price >= 0),
    cost NUMERIC(20,8) NOT NULL CHECK (cost > 0 AND cost <= 10000000000),
    balance_after NUMERIC(20,8) NOT NULL CHECK (balance_after >= 0),
    config_version BIGINT NOT NULL CHECK (config_version > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS lottery_chance_purchases_user_idx ON lottery_chance_purchases(user_id,id DESC);
