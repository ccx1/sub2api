-- 保底进度与用户次数同一行加锁；旧配置默认关闭，不追溯历史抽数。
ALTER TABLE lottery_accounts
    ADD COLUMN IF NOT EXISTS guarantee_progress JSONB NOT NULL DEFAULT '{}'::jsonb;
