# SCIS - Stratford Company Information System

SCIS runs Stratford Technology from one terminal system: showroom sales,
the service counter, work orders, and later warehouses, fleet, accounting and
HR. It is terminal-first on purpose: an 80x24 screen over SSH, numbered
lines, `CHANGE WHICH LINE?`, drop-downs for every fixed choice, function keys
on line 24, and colors by environment (PROD is navy blue). It is modeled on
the 2018-2021 SwayTECH SCIS design documents and a MultiValue/AccuTerm
reference screen.

The full design is the SCIS specification (Claude Doc, owner's account).
This repository is the code; when the two disagree, ask the owner.

## What works today (v0.3.0: first slice, fleet, EAP)

| Area | What you can do |
|---|---|
| Screen engine | 80x24 frame (company, location, date on line 1; screen name, the signed-on person centered under S.C.I.S. as "Michael A. Tomc - matomc - 1756" (name with middle initial if set, logon ID, operator number), terminal ID and environment on line 2; message line 22; prompt line 23; keys line 24). Numbered fields, first pass then `CHANGE WHICH LINE?`, drop-downs (arrows, number or first letter, Enter, F3), `^` goes back a field, F1 help, F3 exit, F12 save. Typing over a value replaces it; Enter keeps it. |
| Colors | PROD navy, TRAINING purple, TEST dark green, DEVT dark gray, EXPR dark teal. Titles yellow, labels white, input reverse video, errors white on red with a beep, warnings black on yellow, flags blinking red. Unknown environments fall back to DEVT, never PROD. |
| SSH | Only registered terminal keys get in; each key is one terminal ID (`B100-REG01`). No passwords, forwarding, agent or SFTP at the SSH layer. Unknown keys are refused and their fingerprint logged. Needs a PTY. |
| Users | First, optional middle and last name, and an operator number (1-9999) given with `-operator` or assigned from 1001 up. |
| Logon | USERNAME, PASSWORD, LOGON DOMAIN drop-down (HOMEOFFICE, HUB, BRANCH, MOBILE, LOCAL; defaults to the terminal's domain). LOCAL adds a SUB-SYSTEM drop-down (TRAINING, FLDTEST, LEGACY, DRMGMTSYS, DEVLPMENT, SYSPRGM). The 5th bad password locks the account (`L03LO`). TRAINING logons turn purple. 10 minutes idle signs off. |
| Main menu | The 2018 twelve departments, grouped like the reference screen. The job code decides which appear, and the ones shown are numbered 1, 2, 3... with no gaps. |
| Customers | Create consumer (`C-01-#########`) or business (`B-01-#########-00-0000`) accounts with random numbers; search by account, phone, `LAST,FIRST` or business; view, change and save; 2018 flags shown (alarm flags blink). |
| Work orders | Check in on a GLPI ticket (blank = SCIS opens one). Statuses CI DG WA WP IR QC RP PU CX with allowed moves only. CI to DG needs the Service Authorization (SA) and WA to IR the Estimate Change (EC), recorded as SIGNED - PAPER. F8 shows the GLPI tasks and the labor charge to the exact minute. Labor over the estimate blocks QC/RP until approval. Every move is logged (F9). |
| Accounts on every sale | No walk-ins: CREATE NEW ORDER asks for the customer first, and the database refuses a sale with no account. A customer who refuses to give details can go on the generic Stratford Customer account `42` (consumer) or `52` (business), typed at the customer search, which needs a supervisor override (`SO` endorsement, or a 2-key turn from someone who has it) because those sales are harder to track for returns. Only supervisors and managers are told about them: no screen hints at them, typing them anywhere else answers like any unknown account, the sale screen shows STRATFORD CUSTOMER without the number, and the receipt prints no account number or override note. The approver is saved on the sale. They can't be used for work orders. |
| Transactions | Merchandise sale (`TC-#########`): item numbers from the 2018 matrix, scanner-friendly (item number + Enter), repeat scans add quantity, "enter price/description" items, service items refused (they belong on a job invoice), F8 change line, F9 void line. A price change is a price override (`PO`) and needs a PO endorsement or a 2-key turn (`M05K2`) from someone who has one. |
| Job invoices | Checkout/pickup (`I-#########`): needs status RP, a solved GLPI ticket and the Release and Receipt (RR). The labor line comes from GLPI; parts can be added. The work order moves to PU in the same database transaction as the invoice. |
| Tender | Cash (change, simulated drawer), check, card through the simulated reader (approve, insufficient funds, expired, partial, cancel, timeout, offline; AUTO mode in System Settings: amounts ending .01 decline, .02 time out). PROD takes no simulated cards. |
| Paper | Everything SCIS prints is plain black ASCII text (80 columns x 60 lines, IBM Plex Mono embedded in every PDF, 6 lines per inch, with the document title double size and bold between two bold rules so each printout is easy to tell apart; the font is under the SIL Open Font License, `internal/receipt/fonts/OFL-IBM-Plex.txt`) so it prints on monochrome lasers on the sales floor and in the work areas; no colour, logos or shading. Transaction Receipt and Job Invoice on 8.5x11 as PDF, laid out after the 2018 samples, with a "Branch Manager: First Last" line (Service Center Manager at service centers). The associate shows only as an operator number (e.g. `OPERATOR: 1756`), never by name or logon ID, to protect them. The manager is the General Manager (job 30-01-01) whose home is that location, unless `scis location manager` sets a name. Job invoices add a WORK LOG page listing every timed task, the exact minutes and the math. Simulated payments are stamped `*** SIMULATED - NOT A REAL PAYMENT ***`. Reprint from VIEW PAST ORDER (F6). |
| Forms | The five test signature forms (version TEST-1, marked SAMPLE FORM - FOR TESTING ONLY): Service Authorization, Estimate Change, Data Work Waiver and Release and Receipt from the work order (F6=FORMS), Quote Acceptance from a business account (F6). Each is one ASCII page with the operator number and a black Code 39 barcode (e.g. `SA-123456789`) so the signed scan can file itself later. |
| Transportation (fleet) | ADD VEHICLE (VIN, year, make, model, color, plate, county, tag expiry, starting miles, home location and the hub garage that services it; starts UNPR), EDIT VEHICLE (status drop-down UNPR PRKD ASGN LOAN OSRV TOTL AUCT SOLD RETR, assigned driver, per-vehicle oil interval), ADD MILES FOR WEEK (week ending Saturday; lower than the last reading is refused, over 3,000 in a week asks), SERVICE DUE, VIEW SERVICE LOG and a printed VEHICLE SERVICE LOG in the 2018 layout (Date, Code, Description, Miles). Every change writes a 2018 log code (VIDA, VIDC, PROS, INTM, ISRV, ASGN, USGN, LOAN, status codes). Service entries say who did the work: IN HOUSE at the hub garage (the normal case, since hubs do fleet repairs to save money) or OUTSIDE with the shop name and a reason, plus the cost. RMAN (routine maintenance) brings up the routine checklist (oil and filter, tire rotation, tire pressure and tread, air filter, cabin filter, wipers, fluids, brakes, lights, battery and belts, multi-point inspection) for the tech to mark DONE, CHANGED or NOT DONE on each line. F8 sends a service request (SREQ) to the vehicle's hub garage. One fleet plan, adjustable per vehicle: routine maintenance every 5,000 miles or 6 months, whichever comes first, warned 500 miles or 14 days ahead, whichever comes first; the 50,000-mile services M50K to M250 warned 1,000 miles ahead; tag renewal warned 30 days ahead. No retirement flag: techs and supervisors decide. Drivers (job codes with the `MILES` menu, e.g. 30-04-01) see only ADD MILES FOR WEEK for the vehicle assigned to them. Home office sees every vehicle; a branch or hub sees the ones based or garaged there. |
| Human Resources: EAP and PDAP | The 2018 Education Accreditation Program (tuition back by grade, a GPA bonus per semester and part of the book cost, for an employee, spouse or child at an accredited college, university or trade school) and Professional Development Accreditation Program (exam and renewal fees for certifications on the approved list). HR opens one EAP account per employee, enters the turn-in forms (semester transcript with each class, or the certification), and the claim waits for approval. Approving or denying takes the `EA` endorsement or a 2-key turn, and never by the employee being paid or the person who entered it. Approval works out the tax-free and taxable parts against the yearly cap. `scis eap export` sends approved claims to payroll in one batch. Every claim prints an ASCII claim summary. Job codes 10-07-01 HR Associate and 10-07-02 HR Department Manager. Rules, math and placeholders: `docs/EAP.md`. |
| Time zones | Every location has its own time zone (`locations.time_zone`, default America/New_York). Line 1, screen dates and receipts use the location's clock, never the server's; times are stored in UTC. The business day and nightly process, when built, follow the same rule. |
| Audit | Logons, failures, lockouts, saves, status moves, overrides, card results and reprints go to `audit_log`. |

### Stubbed or not built yet

- **GLPI** is a stub (`internal/glpi`). Any ticket number "exists": numbers
  ending 0-6 come back SOLVED with two timed tasks; 7-9 are still being
  worked. Tickets SCIS opens itself stay NEW. The real client (GLPI REST API,
  app token plus a least-privilege `svc-` user token) comes with SCIS-DEVT01.
- **Card processing** is simulated. Real processing (Ingenico Lane through
  Datacap) is the last thing built, by decision.
- **Printing** writes PDFs to `SCIS_SPOOL`. Sending them to the terminal's
  laser printer comes next.
- **Cash drawer** (APG NetPRO) is a message for now.
- **Signatures** are paper only (SA, EC, RR prompts). Forms print, but the
  versioned FORMS file and scan filing come later; the wording is placeholder
  text a lawyer must review.
- Departments other than Sales, Front Office, Transportation, Human Resources and System Settings say
  `NOT BUILT YET`. Quotes, returns, record tiers (branch/hub/archive), pins,
  AR, journal export and the rest of HR are in the spec, not the code.
- Driver's license and date of birth from the 2018 account form are left out
  until the owner decides they are needed (less personal data to protect).

## Running it

Needs Go 1.24+ and PostgreSQL 16.

```sh
# 1. database (once)
sudo -u postgres psql -c "CREATE ROLE scis LOGIN PASSWORD 'pick-a-password';"
sudo -u postgres psql -c "CREATE DATABASE scis_devt OWNER scis;"

# 2. build and create the tables
go build -o scis ./cmd/scis
export SCIS_DSN='postgres://scis:pick-a-password@localhost/scis_devt'
./scis migrate

# 3. a user (asks for a 12+ character password)
./scis user add MATOMC -first MICHAEL -middle A -last TOMC -operator 1756 \
    -job 10-01-06 -location B999 \
    -domains HOMEOFFICE,BRANCH,LOCAL -subsystems TRAINING,DEVLPMENT -endorse PO

# 4. a terminal: the device's own SSH public key
./scis terminal add B999-REG01 -location B999 -key "$(cat ~/.ssh/id_ed25519.pub)"

# 5. serve, then connect from that device
SCIS_ENV=DEVT ./scis serve
ssh -t -p 2222 terminal@localhost
```

Fleet: run `./scis fleet check` once a night (for example 03:00
from a systemd timer) to write AREQ and AMSG entries for service coming due
(each only once until it is done) and AMSG for missing weekly miles.
`./scis fleet plan` shows the plan; `-oil-miles`, `-oil-months`,
`-warn-miles`, `-warn-days`, `-big-warn-miles` and `-tag-warn-days` change it.

EAP: `./scis eap plan` shows or changes the award plan, `./scis eap export
-out FILE.csv` writes the payroll batch, and `./scis eap cert list|add|retire`
keeps the PDAP certification list. Give HR approvers the endorsement with
`-endorse EA` on `user add`.

`./scis local -terminal B999-REG01` runs one terminal on the current console
without SSH (development only).

Settings (environment variables):

| Variable | Default | Meaning |
|---|---|---|
| `SCIS_DSN` | (required) | PostgreSQL connection string |
| `SCIS_ENV` | `DEVT` | `PROD`, `TEST`, `DEVT` or `EXPR` |
| `SCIS_LISTEN` | `:2222` | SSH listen address |
| `SCIS_HOSTKEY` | `scis_host_ed25519` | host key file, created (0600) if missing |
| `SCIS_SPOOL` | `spool` | where receipt PDFs go |
| `SCIS_COMPANY` | `STRATFORD TECHNOLOGY` | line 1 company name |

Admin commands: `scis user passwd NAME`, `scis user unlock NAME`,
`scis location manager B100 "FIRST LAST"` (blank name = use the General Manager).

## Testing

```sh
go test ./...                                  # unit tests
SCIS_TEST_DSN=postgres://scis:...@localhost/scis_test go test -p 1 ./...
```

With `SCIS_TEST_DSN` set, `internal/server` runs an end-to-end session over
real SSH: logon (bad password, domain drop-down), menu filtering, customer,
work order through every gate, pickup with a job invoice paid by simulated
card, a transaction with a 2-key-turn price override paid in cash, PDF
receipts, a TRAINING logon (purple), PROD (navy, no simulated cards) and the
5-strike lockout. **It drops and recreates the `public` schema of that
database**, so point it at a throwaway one. `SCIS_SHOTS=/dir` saves HTML
screenshots of the key screens.

## Layout

```
cmd/scis            server, local console, migrate, user and terminal admin
internal/term       screen engine: screen, keys, forms, drop-downs, menus, themes
internal/app        the SCIS screens (logon, menus, customers, work orders, sales)
internal/store      PostgreSQL; migrations/*.sql are embedded and applied in order
internal/glpi       GLPI ticket reader (stub for now) and exact-minute labor math
internal/pay        card reader layer (simulator for now)
internal/receipt    plain ASCII pages (receipt, invoice, work log, forms) -> PDF
internal/server     SSH front door
internal/vt         small terminal emulator for tests and screenshots
docs/               codes and decisions
```

## Security notes

- Terminals authenticate by SSH key (one key, one terminal ID); people sign
  in on the SCIS logon screen. Passwords are bcrypt (cost 12), 12+ characters.
- Nothing listens publicly. The lab plan puts SCIS-DEVT01 on Staging VLAN 75
  with SSH reachable only from the RDS host (for the Wyse thin client) and
  admin devices.
- Error messages on screen never show database details; they go to the log.
- No secrets in this repository. Use environment variables or a root-only
  env file on the server.
