-- Education Accreditation Program (EAP) and Professional Development
-- Accreditation Program (PDAP), from the 2018 SwayTECH Human Resources
-- documents. Money in cents. Amounts marked PLACEHOLDER in docs/EAP.md are
-- the owner's to confirm; all of them live in eap_plan so HR can change
-- them with `scis eap plan` without a code change.

CREATE TABLE eap_plan (
    id                  BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    ft_grade_pct        INTEGER[] NOT NULL DEFAULT '{100,75,50,25,0}',          -- A B C D F, full-time (2018)
    pt_grade_pct        INTEGER[] NOT NULL DEFAULT '{75,50,25,10,0}',           -- part-time
    ft_gpa_bonus_cents  BIGINT[]  NOT NULL DEFAULT '{100000,75000,50000,25000}', -- 4.0+, 3.0-3.99, 2.0-2.99, 1.0-1.99 (2018)
    pt_gpa_bonus_cents  BIGINT[]  NOT NULL DEFAULT '{75000,50000,25000,10000}',
    ft_books_pct        INTEGER NOT NULL DEFAULT 50,                             -- 2018
    pt_books_pct        INTEGER NOT NULL DEFAULT 25,
    tax_free_cap_cents  BIGINT  NOT NULL DEFAULT 525000                          -- IRS section 127, per employee per calendar year
);
INSERT INTO eap_plan DEFAULT VALUES;

-- One active school account per employee (2018: "only 1 active account at
-- a time per employee"). Transferred or graduated = INACTIVE.
CREATE TABLE eap_accounts (
    account_no      TEXT PRIMARY KEY,                 -- EA-#########
    username        TEXT NOT NULL REFERENCES users(username),
    student_name    TEXT NOT NULL,
    relation        TEXT NOT NULL CHECK (relation IN ('SELF','SPOUSE','CHILD')),
    school_name     TEXT NOT NULL,
    school_address  TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE','INACTIVE')),
    inactive_reason TEXT NOT NULL DEFAULT '',
    opened_by       TEXT NOT NULL,
    opened_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    closed_by       TEXT NOT NULL DEFAULT '',
    closed_at       TIMESTAMPTZ
);
CREATE UNIQUE INDEX eap_accounts_one_active ON eap_accounts(username) WHERE status = 'ACTIVE';

-- A claim is one turn-in form. EAP = one transcript per semester from the
-- account's school; PDAP = one certification exam or renewal fee.
CREATE TABLE eap_claims (
    claim_no          TEXT PRIMARY KEY,               -- EAP-######### or PDAP-#########
    program           TEXT NOT NULL CHECK (program IN ('EAP','PDAP')),
    username          TEXT NOT NULL REFERENCES users(username), -- the employee who is paid
    account_no        TEXT REFERENCES eap_accounts(account_no), -- EAP only
    relation          TEXT NOT NULL DEFAULT 'SELF',
    semester          TEXT NOT NULL DEFAULT '' CHECK (semester IN ('','FALL','SPRING','SUMMER')),
    school_year       TEXT NOT NULL DEFAULT '',       -- 2026-2027
    enrollment        TEXT NOT NULL DEFAULT '' CHECK (enrollment IN ('','FULL-TIME','PART-TIME')),
    gpa_hundredths    INTEGER NOT NULL DEFAULT 0,     -- 3.67 = 367, truncated, never rounded up
    tuition_cents     BIGINT NOT NULL DEFAULT 0,      -- credits x price per credit hour
    tuition_award_cents BIGINT NOT NULL DEFAULT 0,
    gpa_bonus_cents   BIGINT NOT NULL DEFAULT 0,
    books_cents       BIGINT NOT NULL DEFAULT 0,
    books_award_cents BIGINT NOT NULL DEFAULT 0,
    cert_issuer       TEXT NOT NULL DEFAULT '',       -- PDAP
    cert_name         TEXT NOT NULL DEFAULT '',
    cert_activity     TEXT NOT NULL DEFAULT '' CHECK (cert_activity IN ('','COMPLETED','RENEWAL')),
    license_no        TEXT NOT NULL DEFAULT '',
    passed_on         DATE,
    fee_cents         BIGINT NOT NULL DEFAULT 0,
    total_cents       BIGINT NOT NULL,
    taxable_cents     BIGINT NOT NULL DEFAULT 0,      -- worked out at approval
    status            TEXT NOT NULL DEFAULT 'SUBMITTED' CHECK (status IN ('SUBMITTED','APPROVED','DENIED','EXPORTED')),
    entered_by        TEXT NOT NULL,
    entered_operator  INTEGER NOT NULL DEFAULT 0,
    entered_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_by        TEXT NOT NULL DEFAULT '',
    decided_operator  INTEGER NOT NULL DEFAULT 0,
    decided_at        TIMESTAMPTZ,
    tax_year          INTEGER NOT NULL DEFAULT 0,
    deny_reason       TEXT NOT NULL DEFAULT '',
    export_batch      TEXT NOT NULL DEFAULT '',
    exported_at       TIMESTAMPTZ,
    CHECK (program = 'PDAP' OR account_no IS NOT NULL)
);
-- 2018: ONE transcript per semester. A denied claim can be entered again.
CREATE UNIQUE INDEX eap_claims_one_per_semester ON eap_claims(account_no, semester, school_year)
    WHERE program = 'EAP' AND status <> 'DENIED';
CREATE INDEX eap_claims_status ON eap_claims(status);
CREATE INDEX eap_claims_user ON eap_claims(username);

CREATE TABLE eap_classes (
    claim_no     TEXT NOT NULL REFERENCES eap_claims(claim_no),
    line_no      INTEGER NOT NULL,
    class_name   TEXT NOT NULL,
    subject      TEXT NOT NULL DEFAULT '',
    credits      INTEGER NOT NULL CHECK (credits BETWEEN 1 AND 12),
    price_cents  BIGINT NOT NULL CHECK (price_cents >= 0), -- per credit hour
    grade        CHAR(1) NOT NULL CHECK (grade IN ('A','B','C','D','F')),
    award_cents  BIGINT NOT NULL,
    PRIMARY KEY (claim_no, line_no)
);

-- The 2018 approved certification list (updated 11/17/2018). Many of these
-- have since been retired by the issuers; HR keeps the list with
-- `scis eap cert`.
CREATE TABLE pdap_certs (
    issuer TEXT NOT NULL,
    name   TEXT NOT NULL,
    active BOOLEAN NOT NULL DEFAULT true,
    PRIMARY KEY (issuer, name)
);
INSERT INTO pdap_certs (issuer, name)
SELECT 'COMPTIA', unnest(ARRAY['A+','CLOUD ESSENTIALS','IT FUNDAMENTALS','PROJECT+','CLOUD+','CYSA+','LINUX+',
    'NETWORK+','SECURITY+','SERVER+','CASP+','PENTEST+'])
UNION ALL SELECT 'CISCO', unnest(ARRAY['CCENT','CCNA DATA CENTER','CCNA ROUTING AND SWITCHING','CCNA VIDEO','CCNA VOICE',
    'CCNA SECURITY','CCNA WIRELESS','CCNA SP','CCNA SP OPERATIONS','CCDA','CCNP DATA CENTER','CCNP','CCNP VOICE',
    'CCNP SECURITY','CCNP WIRELESS','CCNP SP','CCNP SP OPERATIONS','CCDP','CCIE DATA CENTER',
    'CCIE ROUTING AND SWITCHING','CCIE VOICE','CCIE SECURITY','CCIE WIRELESS','CCIE SP','CCIE SP OPERATIONS','CCDE','CCAR'])
UNION ALL SELECT 'MICROSOFT', unnest(ARRAY['MTA: IT INFRASTRUCTURE','MTA: DATABASE','MTA: DEVELOPER',
    'MCSA: CLOUD PLATFORM','MCSA: DATA SCIENCE','MCSA: LINUX ON AZURE','MCSA: MICROSOFT DYNAMICS 365',
    'MCSA: MICROSOFT DYNAMICS 365 FOR OPERATIONS','MCSA: OFFICE 365','MCSA: SQL 2016 BI DEVELOPMENT',
    'MCSA: SQL 2016 DATABASE ADMINISTRATOR','MCSA: SQL 2016 DATABASE DEVELOPMENT','MCSA: SQL SERVER 2012/2014',
    'MCSA: UNIVERSAL WINDOWS PLATFORM','MCSA: WEB APPLICATIONS','MCSA: WINDOWS 10','MCSA: WINDOWS SERVER 2012',
    'MCSA: WINDOWS SERVER 2016','MCSD: APP BUILDER','MCSE: BUSINESS APPLICATIONS',
    'MCSE: CLOUD PLATFORM AND INFRASTRUCTURE','MCSE: DATA MANAGEMENT AND ANALYTICS','MCSE: MOBILITY',
    'MCSE: PRODUCTIVITY','MOS: MICROSOFT OFFICE SPECIALIST','MOS: EXPERT 2013','MOS: EXPERT 2016',
    'MOS: MASTER 2013','MOS: MASTER 2016','MICROSOFT OFFICE SPECIALIST 2013','MICROSOFT OFFICE SPECIALIST 2016'])
UNION ALL SELECT 'ISC2', unnest(ARRAY['CISSP','SSCP','CCSP','CAP','CSSLP','HCISSP','CISSP-ISSAP','CISSP-ISSEP',
    'CISSP-ISSMP','ISC2 ASSOCIATE']);

-- 2018 Human Resources job codes. Approving a claim also needs the EA
-- endorsement (or a 2-key turn from someone who has it).
INSERT INTO job_codes (code, title, comp, grade, menus) VALUES
 ('10-07-01', 'HUMAN RESOURCES ASSOCIATE',          'S', 'SLRY', '{HR}'),
 ('10-07-02', 'HUMAN RESOURCES DEPARTMENT MANAGER', 'S', 'SLRY', '{HR}')
ON CONFLICT (code) DO NOTHING;
