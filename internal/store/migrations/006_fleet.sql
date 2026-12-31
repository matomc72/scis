-- Fleet (Transportation department), owner decisions 2026-12-31:
-- * routine maintenance and the 50,000-mile services are due by miles OR
--   time, whichever comes first, with an early warning (also whichever
--   comes first);
-- * one maintenance plan for the whole fleet, adjustable per vehicle;
-- * routine maintenance shows a checklist the service tech marks;
-- * hubs do the fleet repair work in house (each vehicle has a garage hub);
-- * no automatic retirement flag: techs and supervisors decide.

-- the one fleet-wide maintenance plan (row id 1)
CREATE TABLE fleet_plan (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    oil_miles       INTEGER NOT NULL,   -- routine maintenance every N miles
    oil_months      INTEGER NOT NULL,   -- ... or N months
    warn_miles      INTEGER NOT NULL,   -- warn this many miles ahead
    warn_days       INTEGER NOT NULL,   -- ... or this many days ahead
    big_every       INTEGER NOT NULL,   -- M50K, M100 ... every N miles
    big_max         INTEGER NOT NULL,   -- last one (M250)
    big_warn_miles  INTEGER NOT NULL,
    tag_warn_days   INTEGER NOT NULL
);
INSERT INTO fleet_plan VALUES (1, 5000, 6, 500, 14, 50000, 250000, 1000, 30);

CREATE TABLE vehicles (
    vehicle_id     TEXT PRIMARY KEY,                       -- T2680
    vin            TEXT NOT NULL DEFAULT '',
    year           INTEGER NOT NULL DEFAULT 0,
    make           TEXT NOT NULL DEFAULT '',
    model          TEXT NOT NULL DEFAULT '',
    color          TEXT NOT NULL DEFAULT '',
    status         TEXT NOT NULL DEFAULT 'UNPR'
                   CHECK (status IN ('UNPR','PRKD','ASGN','LOAN','OSRV','TOTL','AUCT','SOLD','RETR')),
    home_location  TEXT NOT NULL REFERENCES locations(code),
    garage_hub     TEXT NOT NULL REFERENCES locations(code), -- the hub that services it
    assigned_to    TEXT NOT NULL DEFAULT '',                 -- username while ASGN/LOAN
    assigned_on    DATE,
    plate          TEXT NOT NULL DEFAULT '',
    county         TEXT NOT NULL DEFAULT '',
    tags_expire    DATE,
    miles          INTEGER NOT NULL DEFAULT 0,
    in_service_on  DATE,
    last_oil_miles INTEGER NOT NULL DEFAULT 0,
    last_oil_on    DATE,
    last_big       INTEGER NOT NULL DEFAULT 0,               -- 50000 after an M50K
    oil_miles      INTEGER,                                  -- per-vehicle plan; NULL = fleet plan
    oil_months     INTEGER,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- The service log, 2018 format (Date | Service Code | Description | Miles).
-- Append-only: entries are never edited; AREQs are closed by the entry
-- that did the work (closed_by).
CREATE TABLE vehicle_log (
    id          BIGSERIAL PRIMARY KEY,
    vehicle_id  TEXT NOT NULL REFERENCES vehicles(vehicle_id),
    entry_on    DATE NOT NULL,                -- in the vehicle's home location's time zone
    logged_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    code        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    miles       INTEGER,                      -- NULL prints N/A
    username    TEXT NOT NULL,                -- SYSTEM for AREQ/AMSG
    operator_no INTEGER NOT NULL DEFAULT 0,
    done_by     TEXT NOT NULL DEFAULT '' CHECK (done_by IN ('','HUB','OUTSIDE')),
    vendor      TEXT NOT NULL DEFAULT '',     -- outside shop and why
    cost_cents  BIGINT NOT NULL DEFAULT 0,
    due_key     TEXT NOT NULL DEFAULT '',     -- AREQ/AMSG: OIL, M100, TAGS:2027-08-11, MLEU:2026-12-26
    closed_by   BIGINT REFERENCES vehicle_log(id)
);
CREATE INDEX vehicle_log_vehicle ON vehicle_log(vehicle_id, id);
CREATE INDEX vehicle_log_open ON vehicle_log(vehicle_id, due_key) WHERE code IN ('AREQ','AMSG') AND closed_by IS NULL;

-- routine maintenance checklist marked by the tech on an RMAN entry
CREATE TABLE vehicle_checks (
    log_id  BIGINT NOT NULL REFERENCES vehicle_log(id),
    line_no INTEGER NOT NULL,
    item    TEXT NOT NULL,
    result  TEXT NOT NULL CHECK (result IN ('DONE','CHANGED','NOT DONE')),
    PRIMARY KEY (log_id, line_no)
);

-- 2018 hub job codes for Transportation
INSERT INTO job_codes (code, title, comp, grade, menus) VALUES
 ('10-01-09', 'CHIEF TRANSPORTATION OFFICER (CTO)',     'S', 'SLRY', '{SALES,FRONT,TRANS,WHSE}'),
 ('20-05-01', 'TRANSPORTATION SPECIALIST ASSOCIATE',    'S', 'SLRY', '{TRANS}'),
 ('20-05-02', 'TRANSPORTATION SPECIALIST ASSOCIATE',    'H', 'GRD1', '{TRANS}'),
 ('20-05-03', 'TRANSPORTATION MECHANIC ASSOCIATE',      'S', 'SLRY', '{TRANS}'),
 ('20-05-04', 'TRANSPORTATION MECHANIC ASSOCIATE',      'H', 'GRD2', '{TRANS}'),
 ('20-05-05', 'TRANSPORTATION MANAGER',                 'S', 'SLRY', '{TRANS}')
ON CONFLICT (code) DO NOTHING;

-- Drivers (technology specialists in the field) only enter weekly miles:
-- MILES opens the Transportation menu with ADD MILES FOR WEEK alone.
UPDATE job_codes SET menus = array_append(menus, 'MILES')
 WHERE code IN ('30-04-01') AND NOT ('MILES' = ANY(menus));
