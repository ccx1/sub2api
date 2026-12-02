-- 每个受邀用户只能为一次邀请抽奖奖励贡献资格，规则变化或关系变化不重复奖励。
CREATE TABLE IF NOT EXISTS lottery_invitation_grants (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    config_version BIGINT NOT NULL CHECK (config_version > 0),
    required_invitees BIGINT NOT NULL CHECK (required_invitees BETWEEN 1 AND 10000),
    qualified_invitees BIGINT NOT NULL CHECK (qualified_invitees > 0 AND qualified_invitees % required_invitees = 0),
    count BIGINT NOT NULL CHECK (count > 0 AND count <= 9007199254740991),
    min_recharge_cny NUMERIC(20,2) NOT NULL CHECK (min_recharge_cny > 0 AND min_recharge_cny <= 1000000000000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS lottery_invitation_grants_user_idx ON lottery_invitation_grants(user_id,id DESC);

CREATE TABLE IF NOT EXISTS lottery_invitation_credits (
    invitee_id BIGINT PRIMARY KEY REFERENCES users(id),
    grant_id BIGINT NOT NULL REFERENCES lottery_invitation_grants(id),
    inviter_id BIGINT NOT NULL REFERENCES users(id),
    CHECK (invitee_id <> inviter_id)
);
CREATE INDEX IF NOT EXISTS lottery_invitation_credits_inviter_idx ON lottery_invitation_credits(inviter_id);
