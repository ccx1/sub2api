-- 默认碎片继续以 lottery_accounts.fragments 为唯一余额来源，升级不搬移或清空资产。
CREATE TABLE IF NOT EXISTS lottery_fragment_types (
    fragment_id VARCHAR(100) PRIMARY KEY,
    name VARCHAR(100) NOT NULL,
    description VARCHAR(500) NOT NULL DEFAULT '',
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
INSERT INTO lottery_fragment_types(fragment_id,name) VALUES('default','通用碎片') ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS lottery_fragment_wallets (
    user_id BIGINT NOT NULL REFERENCES users(id),
    fragment_id VARCHAR(100) NOT NULL REFERENCES lottery_fragment_types(fragment_id),
    balance BIGINT NOT NULL DEFAULT 0 CHECK(balance BETWEEN 0 AND 9007199254740991),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY(user_id,fragment_id),
    CHECK(fragment_id <> 'default')
);

ALTER TABLE lottery_wallet_entries ADD COLUMN IF NOT EXISTS fragment_id VARCHAR(100) NOT NULL DEFAULT 'default';
ALTER TABLE lottery_wallet_entries ADD COLUMN IF NOT EXISTS fragment_name VARCHAR(100) NOT NULL DEFAULT '通用碎片';
CREATE INDEX IF NOT EXISTS lottery_wallet_entries_user_fragment_idx ON lottery_wallet_entries(user_id,fragment_id,id DESC);

ALTER TABLE lottery_exchanges ADD COLUMN IF NOT EXISTS rule_id VARCHAR(100) NOT NULL DEFAULT 'legacy';
ALTER TABLE lottery_exchanges ADD COLUMN IF NOT EXISTS source_fragment_id VARCHAR(100) NOT NULL DEFAULT 'default';
ALTER TABLE lottery_exchanges ADD COLUMN IF NOT EXISTS source_fragment_name VARCHAR(100) NOT NULL DEFAULT '通用碎片';
ALTER TABLE lottery_exchanges ADD COLUMN IF NOT EXISTS reward_type VARCHAR(20) NOT NULL DEFAULT 'balance';
ALTER TABLE lottery_exchanges ADD COLUMN IF NOT EXISTS target_fragment_id VARCHAR(100);
ALTER TABLE lottery_exchanges ADD COLUMN IF NOT EXISTS target_fragment_name VARCHAR(100) NOT NULL DEFAULT '';
ALTER TABLE lottery_exchanges ADD COLUMN IF NOT EXISTS target_fragment_count BIGINT NOT NULL DEFAULT 0;
ALTER TABLE lottery_exchanges DROP CONSTRAINT IF EXISTS lottery_exchanges_balance_check;
ALTER TABLE lottery_exchanges DROP CONSTRAINT IF EXISTS lottery_exchanges_reward_check;
ALTER TABLE lottery_exchanges ADD CONSTRAINT lottery_exchanges_reward_check CHECK (
    (reward_type='balance' AND balance>0 AND target_fragment_id IS NULL AND target_fragment_count=0)
    OR (reward_type='fragment' AND balance=0 AND target_fragment_id IS NOT NULL
        AND target_fragment_id<>source_fragment_id AND target_fragment_count BETWEEN 1 AND 1000000)
);

CREATE TABLE IF NOT EXISTS lottery_fragment_rule_versions (
    rule_id VARCHAR(100) PRIMARY KEY,
    version BIGINT NOT NULL CHECK(version>0),
    rule JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 旧结果只补种类标识，不覆盖原有奖品名称、数量、金额或幂等结果。
UPDATE lottery_draws SET prize=prize||jsonb_build_object('fragment_id','default','fragment_name','通用碎片')
WHERE prize->>'type'='fragment' AND NOT(prize ? 'fragment_id');
