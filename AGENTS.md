# Working on SCIS (all coding agents)

- The owner decides scope and releases. Work on a topic branch, open a pull
  request, never merge or deploy yourself.
- Keep it terminal-first: 80x24, uppercase screen text, numbered lines with
  `CHANGE WHICH LINE?`, drop-downs for every fixed choice, F-keys on line 24.
  PROD is navy blue. Don't add web front ends unless the owner asks.
- Keep the 2018 SwayTECH codes (account numbers, flags, item numbers, job
  codes, message codes, fleet codes) unless the owner changes them. New
  message codes go in `docs/CODES.md`.
- Money is integer cents. GLPI labor is exact minutes, never rounded; only
  the final money is rounded to the cent.
- Store times in UTC; show and group them (screens, receipts, business day,
  nightly process) in the location's own time zone, never the server's.
- Finished sales are never edited; returns and corrections are new linked
  records.
- Card processing stays simulated until the owner says otherwise, and the
  simulator must refuse PROD.
- No secrets, real customer data or database dumps in the repository.
- Before a pull request: `gofmt -l .` empty, `go vet ./...`, and
  `go test -p 1 ./...` with `SCIS_TEST_DSN` pointing at a throwaway database.
  Say what you ran and what you didn't.
- Update README.md when what works changes.
