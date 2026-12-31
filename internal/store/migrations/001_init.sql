-- SCIS first slice schema. Money is stored in cents (BIGINT). Codes follow
-- the 2018 SwayTECH documents where they exist.

CREATE TABLE locations (
    code        TEXT PRIMARY KEY,          -- CO, B100, H900, S1000, DC01, B999, H9898, S7277
    kind        TEXT NOT NULL CHECK (kind IN ('HOMEOFFICE','BRANCH','HUB','SERVICE','DATACENTER')),
    name        TEXT NOT NULL,
    address1    TEXT NOT NULL DEFAULT '',
    city        TEXT NOT NULL DEFAULT '',
    state       TEXT NOT NULL DEFAULT '',
    zip         TEXT NOT NULL DEFAULT '',
    phone       TEXT NOT NULL DEFAULT '',
    manager     TEXT NOT NULL DEFAULT '',
    tax_rate_bp INTEGER NOT NULL DEFAULT 0, -- basis points: 725 = 7.25%
    is_test     BOOLEAN NOT NULL DEFAULT false
);

CREATE TABLE job_codes (
    code   TEXT PRIMARY KEY,               -- 30-01-01
    title  TEXT NOT NULL,
    comp   TEXT NOT NULL DEFAULT 'S',      -- S, H, C
    grade  TEXT NOT NULL DEFAULT 'SLRY',
    menus  TEXT[] NOT NULL DEFAULT '{}'    -- main-menu option codes this job opens
);

CREATE TABLE users (
    username      TEXT PRIMARY KEY,        -- MATOMC
    full_name     TEXT NOT NULL,
    job_code      TEXT NOT NULL REFERENCES job_codes(code),
    home_location TEXT NOT NULL REFERENCES locations(code),
    domains       TEXT[] NOT NULL DEFAULT '{BRANCH}',  -- HOMEOFFICE, HUB, BRANCH, MOBILE, LOCAL
    subsystems    TEXT[] NOT NULL DEFAULT '{}',        -- LOCAL sub-systems allowed
    endorsements  TEXT[] NOT NULL DEFAULT '{}',        -- TO, TO-E, PO, IO, ER
    password_hash TEXT NOT NULL,
    failed_logons INTEGER NOT NULL DEFAULT 0,
    locked        BOOLEAN NOT NULL DEFAULT false,
    active        BOOLEAN NOT NULL DEFAULT true,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE terminals (
    terminal_id    TEXT PRIMARY KEY,       -- B100-REG01
    location       TEXT NOT NULL REFERENCES locations(code),
    domain         TEXT NOT NULL DEFAULT 'BRANCH',
    key_fingerprint TEXT UNIQUE,           -- SHA256:... of the device's SSH key
    printer        TEXT NOT NULL DEFAULT '',
    drawer         TEXT NOT NULL DEFAULT '',
    pinpad         TEXT NOT NULL DEFAULT 'SIMULATED',
    active         BOOLEAN NOT NULL DEFAULT true
);

CREATE TABLE customers (
    account     TEXT PRIMARY KEY,          -- C-01-######### or B-01-#########-00-0000
    kind        CHAR(1) NOT NULL CHECK (kind IN ('C','B')),
    first_name  TEXT NOT NULL DEFAULT '',
    last_name   TEXT NOT NULL DEFAULT '',
    business    TEXT NOT NULL DEFAULT '',
    address1    TEXT NOT NULL DEFAULT '',
    address2    TEXT NOT NULL DEFAULT '',
    city        TEXT NOT NULL DEFAULT '',
    state       TEXT NOT NULL DEFAULT '',
    zip         TEXT NOT NULL DEFAULT '',
    phone       TEXT NOT NULL DEFAULT '',
    email       TEXT NOT NULL DEFAULT '',
    flags       TEXT[] NOT NULL DEFAULT '{}',
    location    TEXT NOT NULL REFERENCES locations(code),
    created_by  TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX customers_phone ON customers(phone);
CREATE INDEX customers_last ON customers(upper(last_name));
CREATE INDEX customers_business ON customers(upper(business));

CREATE TABLE items (
    item_no     INTEGER PRIMARY KEY,
    description TEXT NOT NULL,
    price_cents BIGINT NOT NULL DEFAULT 0,
    tax         TEXT NOT NULL DEFAULT 'N',  -- N or T1
    status      CHAR(1) NOT NULL DEFAULT 'A' CHECK (status IN ('A','C','D','R')),
    enter_price BOOLEAN NOT NULL DEFAULT false, -- "ENTER PRICE" items (098, 099, 023...)
    enter_desc  BOOLEAN NOT NULL DEFAULT false,
    service     BOOLEAN NOT NULL DEFAULT false  -- labor/service lines belong on invoices
);

CREATE TABLE work_orders (
    wo_no        TEXT PRIMARY KEY,         -- WO-#########
    account      TEXT NOT NULL REFERENCES customers(account),
    location     TEXT NOT NULL REFERENCES locations(code),
    glpi_ticket  BIGINT NOT NULL,
    device       TEXT NOT NULL,
    serial       TEXT NOT NULL DEFAULT '',
    problem      TEXT NOT NULL,
    labor_item   INTEGER NOT NULL REFERENCES items(item_no),
    estimate_cents BIGINT NOT NULL DEFAULT 0,
    status       TEXT NOT NULL DEFAULT 'CI',
    created_by   TEXT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX work_orders_account ON work_orders(account);

-- Every status change, with who and why. Never edited.
CREATE TABLE work_order_log (
    id         BIGSERIAL PRIMARY KEY,
    wo_no      TEXT NOT NULL REFERENCES work_orders(wo_no),
    from_status TEXT NOT NULL,
    to_status  TEXT NOT NULL,
    note       TEXT NOT NULL DEFAULT '',
    username   TEXT NOT NULL,
    terminal   TEXT NOT NULL,
    at         TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Transactions (TC-#########) and invoices (I-#########) share this table;
-- doc_kind says which. Rows are never updated after they are finished;
-- returns are new rows linked by original_doc.
CREATE TABLE sales (
    doc_no       TEXT PRIMARY KEY,
    doc_kind     TEXT NOT NULL CHECK (doc_kind IN ('TRANSACTION','INVOICE')),
    account      TEXT REFERENCES customers(account),
    location     TEXT NOT NULL REFERENCES locations(code),
    terminal     TEXT NOT NULL,
    username     TEXT NOT NULL,
    wo_no        TEXT REFERENCES work_orders(wo_no),
    original_doc TEXT REFERENCES sales(doc_no),
    subtotal_cents BIGINT NOT NULL,
    tax_cents    BIGINT NOT NULL,
    total_cents  BIGINT NOT NULL,
    tax_rate_bp  INTEGER NOT NULL,
    simulated    BOOLEAN NOT NULL DEFAULT false,
    env          TEXT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE sale_lines (
    doc_no      TEXT NOT NULL REFERENCES sales(doc_no),
    line_no     INTEGER NOT NULL,
    lc          TEXT NOT NULL DEFAULT '',  -- 2018 line codes: WS IV CI PO IP DI
    item_no     INTEGER NOT NULL REFERENCES items(item_no),
    description TEXT NOT NULL,
    qty         INTEGER NOT NULL,
    tax         TEXT NOT NULL,
    price_cents BIGINT NOT NULL,
    total_cents BIGINT NOT NULL,
    PRIMARY KEY (doc_no, line_no)
);

CREATE TABLE tenders (
    doc_no      TEXT NOT NULL REFERENCES sales(doc_no),
    seq         INTEGER NOT NULL,
    kind        TEXT NOT NULL,             -- CASH, CARD, CHECK, ACCOUNT
    amount_cents BIGINT NOT NULL,
    change_cents BIGINT NOT NULL DEFAULT 0,
    card_brand  TEXT NOT NULL DEFAULT '',
    card_last4  TEXT NOT NULL DEFAULT '',
    auth_code   TEXT NOT NULL DEFAULT '',
    result      TEXT NOT NULL DEFAULT 'APPROVED',
    simulated   BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (doc_no, seq)
);

-- Who did what. Logons, lockouts, saves, overrides.
CREATE TABLE audit_log (
    id        BIGSERIAL PRIMARY KEY,
    at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    username  TEXT NOT NULL DEFAULT '',
    terminal  TEXT NOT NULL DEFAULT '',
    code      TEXT NOT NULL,
    detail    TEXT NOT NULL DEFAULT ''
);
