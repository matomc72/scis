# EAP and PDAP (Human Resources)

Built from the 2018 SwayTECH Human Resources documents: *Education
Accreditation Program (Full-Time Students)*, the *Class Turn-In Form*, and the
*Professional Development Accreditation Program* with its approved
certification list (updated 11/17/2018).

## How it works

1. **Open an EAP account** (HR menu 1): employee logon ID, who the student is
   (the employee, spouse or child), student name, school. One active account
   per employee; close it (menu 2, F10) when the student graduates or changes
   schools, then open a new one.
2. **Enter the EAP turn-in form** (menu 3): semester (fall, spring, summer),
   school year, full-time or part-time as the school counts it, good
   academic standing (must be yes), transcript received (must be yes), book
   cost, then each class from the transcript: name, subject and number,
   credit hours, price per credit hour, letter grade. One transcript per
   semester per account.
3. **Enter the PDAP turn-in form** (menu 4): issuer, certification from the
   approved list, new or renewed, license number, date passed, the exam or
   renewal fee, and that the certificate copy and receipt are in.
4. **Approve or deny** (menu 6, then F10 or F11). It takes the `EA`
   endorsement, or a 2-key turn from someone who has it. The approver can
   never be the employee being paid or the person who entered the form. A
   denial needs a reason. A denied semester can be entered again.
5. **Payroll**: `scis eap export -out FILE.csv` marks every approved claim
   EXPORTED under one batch number and writes the file for the payroll
   service (2018 mailed a check; SCIS pays through the outside payroll
   service, as decided 2026-12-30). The file is created new (never
   overwritten) with 0600 permissions.

Every claim prints a one-page ASCII **EAP/PDAP CLAIM SUMMARY** when it is
submitted, and again with F6 from the claim screen.

## The math

- **Tuition**: each class pays credit hours x price per credit hour x the
  grade percentage. Only tuition; lab, support and other fees are not paid.
- **GPA bonus** per semester from the credit-weighted GPA on the 4.0 scale
  (A 4, B 3, C 2, D 1, F 0). The GPA is cut to two places, never rounded up,
  so 3.996 is 3.99.
- **Books**: a percentage of the book cost.
- Half a cent rounds up. All money is integer cents.

| | Full-time (2018) | Part-time |
|---|---|---|
| A / B / C / D / F | 100 / 75 / 50 / 25 / 0 % | 75 / 50 / 25 / 10 / 0 % |
| GPA 4.0+ / 3.0-3.99 / 2.0-2.99 / 1.0-1.99 | $1,000 / $750 / $500 / $250 | $750 / $500 / $250 / $100 |
| Books | 50 % | 25 % |

`scis eap plan` shows these and changes any of them without a code change.

## Tax split (worked out at approval)

- The employee's own tuition and books are tax-free up to the yearly cap,
  $5,250 per employee per calendar year (IRS section 127), less what was
  already approved tax-free that year. The rest is taxable.
- The GPA bonus is a cash award: taxable.
- A spouse's or child's award: all taxable.
- PDAP exam and renewal fees: tax-free (job-related training).

The claim, the summary and the export show the tax-free and taxable parts.
Claims for one employee are approved one at a time so the cap is never
counted twice.

## PLACEHOLDERS for the owner to confirm

These are easy to change; most are one `scis eap plan` flag.

1. **Part-time scales** (grade percentages, GPA bonus, books 25 %): only the
   full-time sheet is in the archive. The part-time numbers came from the
   earlier spec.
2. **Tax rules**: cap, bonus taxable, family taxable, PDAP tax-free. A tax
   professional should confirm before real money moves. The cap is indexed
   for inflation from 2027; update it with `-tax-free-cap`.
3. **One active account per employee** (2018 wording). This means an
   employee and their child can't both be in school on EAP at once.
4. **Letter grades A-F only**. Plus/minus grades, pass/fail and withdrawals
   aren't handled. W or I could be entered as F (nothing paid).
5. **Whole credit hours, 1 to 12 per class; up to 10 classes per form.**
6. **No yearly dollar limit** on EAP or PDAP beyond the tax split, and no
   limit on PDAP claims per year.
7. **School year turns over in August** (the default on the form; HR can
   type another).
8. **Tax year = the calendar year the claim is approved** in the terminal's
   location time zone.
9. **The certification list is the 2018 list.** Many of those (CCENT, MCSA,
   MCSE, MTA and others) have since been retired by the issuers. Update it
   with `scis eap cert add|retire`.
10. **HR enters every form**; employees don't see their own claims on screen
    yet.
