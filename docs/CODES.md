# SCIS message codes

Line 22 shows a code and a message. The last letters pick the color:
`E` (and `LO`) error, white on red with a beep; `W` warning, black on yellow;
anything else information, green. Codes from the 2018 "SCIS Error Messages and
Descriptions" document are kept as written; the rest are new series.

## 2018 codes in use

| Code | Message |
|---|---|
| L01E | USERNAME/PASSWORD INCORRECT (also shown when the user isn't allowed in that domain, so it reveals nothing) |
| L03LO | ACCOUNT LOCKED OUT. SEE INFOSEC TO UNLOCK (5th bad password) |
| L04I | Information (idle sign-off, not built yet) |
| L05IE | SCIS SYSTEM DOWN. PLEASE CONTACT SCIS IT SERVICES |
| M05K2 | 2-key turn: a second person with the endorsement approves (PO = price override, SO = supervisor override for the generic accounts 42 and 52) |
| MD01E | Insufficient privileges / approval refused |
| MD02W | Leave without saving? |
| MD03I | Read-only information |
| MD04I | Information saved |
| MD07E | Module error. Please contact SCIS IT Services |

## New series (first slice)

| Series | Area | Codes |
|---|---|---|
| F | Forms and menus | F01E invalid line number, F02E line can't be changed here, F03E invalid selection |
| H | Help | H01I help text |
| V | Field checks | V01E required, V02E amount, V03E date, V04E phone, V05E zip, V06E e-mail, V07E quantity |
| C | Customers | C01W no match, C02E restricted account, C03W Quote Acceptance is for business accounts, C04E every sale needs an account (no walk-ins) |
| W | Work orders | W01I none, W02E not found, W03E raise needs EC, W04I use checkout, W05E get form signed, W06W labor over estimate, W07E move not allowed, W08E not ready for pickup |
| G | GLPI | G01E ticket not found, G02E can't open ticket, G03E can't read ticket, G04W not solved yet, G05E must be solved for pickup |
| I | Items | I01E not found, I02E cancelled/deleted, I03E service item on a transaction |
| S | Sales | S01E no items, S02E labor line is from GLPI, S03E document not found |
| P | Payments | P00I approved, P01E simulator refused in PROD, P02E/P03E declined, P04W cancelled, P05E timeout, P06E offline, P07W partial, P08W card charged, finish the sale, P09E/P10E over balance |
| D | Devices | D01I cash drawer open |
| E | Education programs (EAP/PDAP) | E01E no active employee with that logon ID, E02E already has an active EAP account, E03E no active EAP account, E04E a transcript for that semester is already in, E05E not eligible (good standing, transcript, certificate copy or receipt missing), E06E class entry (at least one, credits 1-12, up to 10), E07E approver can't be the employee or the person who entered it, E08E claim not found / no longer waiting for approval, E09I saved, E10E school year format, E11E certification not on the approved list / fee needed, E12W no claims |
| T | Transportation (fleet) | T01E vehicle not found / none at this location / none assigned to you, T02E miles lower than the last reading, T03E service code needs a description (MJRW MIRR PANT LGHT), T04E vehicle already on the fleet, T05W over 3,000 miles in a week (confirm), T07E outside shop needs shop name and reason, T08E assigned-to needs an active logon ID, T09I saved, T10E vehicle ID format, T11E VIN is 17 characters |

The 2018 fleet service-log codes (ISRV, MLEU, RMAN, BRKF, BRKR, BRKA, FLTR,
MJRW, CLSN, PANT, OSRV, ASGN, USGN, LOAN, MISC, INFO, LGHT, AUCT, SOLD, UNPR,
M50K-M250, PRKD, TOTL, MIRR, VIDA, VIDC, VIDD, SREQ, AREQ, AMSG, OPRT, XXXX)
are kept as they were; see `FleetCodes` in `internal/store/fleet.go`.
