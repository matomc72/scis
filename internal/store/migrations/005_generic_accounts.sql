-- No walk-ins (owner, 2026-12-31): every sale needs an account. If a
-- customer refuses to give details, the generic "Stratford Customer"
-- accounts 42 (consumer) and 52 (business) can be used, but only with a
-- supervisor override (SO), because they are harder to track for returns.
INSERT INTO customers (account, kind, first_name, last_name, business, location, created_by) VALUES
 ('42', 'C', 'STRATFORD', 'CUSTOMER', '', 'CO', 'SYSTEM'),
 ('52', 'B', '', '', 'STRATFORD CUSTOMER (BUSINESS)', 'CO', 'SYSTEM')
ON CONFLICT (account) DO NOTHING;

-- who approved a generic-account sale (username; blank on normal sales)
ALTER TABLE sales ADD COLUMN override_by TEXT NOT NULL DEFAULT '';

-- new sales must name an account (old dev rows are left alone)
ALTER TABLE sales ADD CONSTRAINT sales_account_required CHECK (account IS NOT NULL AND account <> '') NOT VALID;
