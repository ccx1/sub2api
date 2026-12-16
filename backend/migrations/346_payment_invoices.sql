-- 申请保存订单及计费快照。驳回后新增一条申请，保留每次扣款和退回的依据。
CREATE TABLE IF NOT EXISTS payment_invoices (
    id BIGSERIAL PRIMARY KEY,
    order_id BIGINT NOT NULL REFERENCES payment_orders(id),
    user_id BIGINT NOT NULL REFERENCES users(id),
    out_trade_no VARCHAR(64) NOT NULL,
    pay_amount NUMERIC(20,2) NOT NULL CHECK (pay_amount > 0),
    base_amount NUMERIC(20,2) NOT NULL CHECK (base_amount >= 0),
    fee NUMERIC(20,8) NOT NULL CHECK (fee >= 0),
    threshold NUMERIC(20,2) NOT NULL,
    percent NUMERIC(7,4) NOT NULL,
    kind VARCHAR(10) NOT NULL CHECK (kind IN ('personal','company')),
    title VARCHAR(200) NOT NULL,
    tax_id VARCHAR(40) NOT NULL DEFAULT '',
    email VARCHAR(254) NOT NULL,
    status VARCHAR(10) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','issued','rejected')),
    invoice_no VARCHAR(80) NOT NULL DEFAULT '',
    download_url TEXT NOT NULL DEFAULT '',
    reason VARCHAR(500) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    processed_at TIMESTAMPTZ,
    processed_by BIGINT,
    CHECK (kind <> 'company' OR tax_id <> ''),
    CHECK (status <> 'issued' OR (invoice_no <> '' AND download_url <> '')),
    CHECK (status <> 'rejected' OR reason <> '')
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_payment_invoices_active ON payment_invoices(order_id) WHERE status <> 'rejected';
CREATE INDEX IF NOT EXISTS idx_payment_invoices_history ON payment_invoices(user_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_payment_invoices_order ON payment_invoices(order_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_payment_invoices_queue ON payment_invoices(status, id DESC);
