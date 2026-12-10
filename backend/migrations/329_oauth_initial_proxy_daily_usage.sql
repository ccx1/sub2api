-- 同一公网 IP 的重复代理记录共享每日限额；日期按策略时区计算。
CREATE TABLE IF NOT EXISTS oauth_initial_proxy_daily_usage (
    ip INET NOT NULL,
    usage_date DATE NOT NULL,
    usage_count BIGINT NOT NULL CHECK (usage_count >= 0),
    PRIMARY KEY (ip, usage_date)
);
