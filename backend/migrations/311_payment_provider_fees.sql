ALTER TABLE payment_provider_instances ADD COLUMN IF NOT EXISTS fee_rate decimal(5,2);
ALTER TABLE payment_provider_instances ADD COLUMN IF NOT EXISTS method_fee_rates jsonb NOT NULL DEFAULT '{}'::jsonb;
