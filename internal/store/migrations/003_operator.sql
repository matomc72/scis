-- Names split into first / middle / last, and an operator number for every
-- user (the 2018 receipts and fleet log show associates by number, e.g. 1756).
ALTER TABLE users ADD COLUMN first_name  TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN middle_name TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN last_name   TEXT NOT NULL DEFAULT '';

UPDATE users SET first_name = split_part(full_name, ' ', 1),
                 last_name  = regexp_replace(full_name, '^.*\s', '')
 WHERE first_name = '';

CREATE SEQUENCE operator_no_seq START 1001;
ALTER TABLE users ADD COLUMN operator_no INTEGER;
UPDATE users SET operator_no = nextval('operator_no_seq') WHERE operator_no IS NULL;
ALTER TABLE users ALTER COLUMN operator_no SET DEFAULT nextval('operator_no_seq');
ALTER TABLE users ALTER COLUMN operator_no SET NOT NULL;
ALTER TABLE users ADD CONSTRAINT users_operator_no_key UNIQUE (operator_no);
ALTER TABLE users ADD CONSTRAINT users_operator_no_range CHECK (operator_no BETWEEN 1 AND 9999);
