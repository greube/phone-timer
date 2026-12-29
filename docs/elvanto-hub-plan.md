# Elvanto on the 24/7 PC: plan

Status: direction approved by Reuben on 27 December 2026. Built: the test program (`elvantotest/`), reading Elvanto, and the service picker on the phone. Not built: the backstage PC showing the bar from the 24/7 PC.

**Why:** handle many services on different days, taken from Elvanto, without loading a PDF each time. No API access.
**Must stay:** simple. One new control on the phone page.

## Shape

- **24/7 PC:** runs EastTimers. Holds every service, timer and report, serves the phones and any Cloudflare Tunnel, and watches Elvanto.
- **Backstage PC:** only shows the bar. If it loses the connection it keeps counting the current timer.
- **Phone:** a service picker at the top, opening on the next service. Each service has its own timers, changes and report.

## Rules

- Elvanto is only ever read.
- Plan changes appear by themselves until the service starts. After that, phones ask first.
- If Elvanto can't be read, the last copy stays and phones say how old it is. Loading a PDF stays as the backup.

## Signing in

The account needs 2FA. Reuben signs in himself, in a browser window on the 24/7 PC that has its own profile. EastTimers uses that window. It never asks for, sees or stores the password or codes, and nobody should send them to anyone. When the login runs out, phones say so and he signs in again.

A view-only Elvanto account is better than an admin one, because whoever can use that PC can use the login.

## Test first

`elvantotest/` notes the layout of the services list and a plan with the words scrambled, then reopens both every half hour to see how long the login lasts. The reader gets written from that file.

Build: `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ElvantoTest.exe ./elvantotest`

## First run, 29 December 2026

On Reuben's laptop, not the 24/7 PC. He signed in, and the program read the services list and a plan, then reopened both by itself. How long the login lasts is still being timed.

- The two layouts in that result file have each other's labels: the pages were opened the wrong way round. The program now refuses that.
- Edge brought his bookmarks and an extension into the test's own profile. Sync and extensions are now switched off, not yet checked on Windows. The real reader needs the same.
- Feeding answers in through a PowerShell pipe didn't work.

## Still open

- **The link between the two PCs.** Until it's built, the bar only shows on the PC that runs EastTimers.
- Songs with their own lengths. The plan read on 29 December 2026 had four in a row, each with a length, so they load as four timers, not one song set.
- Which services. Assumed: every Clayton service, special ones included, no other campus.
- Whether the 24/7 PC runs Windows, stays signed in, and is on the backstage PC's network.
- Whether plans are edited during a service.
- Whether Elvanto's terms allow automated reading. They couldn't be opened from here.
