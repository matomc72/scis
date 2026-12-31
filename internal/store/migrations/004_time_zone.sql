-- Each location keeps its own clock. Screens, receipts and (later) the
-- business day and nightly process use the location's time zone, never the
-- server's. IANA names, e.g. America/New_York, America/Chicago.
ALTER TABLE locations ADD COLUMN time_zone TEXT NOT NULL DEFAULT 'America/New_York';
