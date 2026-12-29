# Service log: design

Status: approved and built 27 December 2026. Not yet used in a real service or with a real tunnel.

**Changed since:** the page is now the service report, with Start and Stop, coloured sections and a PDF, and it opens from the main page. `HANDOFF.md` has the current behaviour where this differs.

**Why:** the team looks back at each service to see what went over time and what happened.
**Must not:** add anything to do or tap during a service. The log writes itself.

## What the team sees

One page per service, newest first.

    Sunday 27 December, 10:00 AM        Finished 4:10 late

    Segment         Planned   Took     Over
    Song set 1        16:00   17:20   +1:20
    Welcome            3:00    2:45   -0:15
    Enjoy News         1:25    1:25
    Preaching         30:00   36:05   +6:05    5 min added at 10:58
    Altar Call         5:00    2:00   -3:00

    What happened
    10:00:04  Song set 1 started
    10:17:24  Welcome started
    10:58:10  Preaching: 5 min added (30:00 to 35:00)
    11:02:40  Preaching stopped, and started again 25 sec later
    ...

- **Over** always compares with the plan, not with the changed timer. Adding 5 minutes must not hide that preaching ran 6 minutes over.
- Changes are shown under the segment's name. The full list of taps is underneath, for anything the summary gets wrong.

## Two layers

1. **What was tapped.** Every start, switch, minute added or taken off, pause, resume, clear, undo, edit and load, with the time. Only ever added to, never rewritten.
2. **What it means.** Segments are worked out from layer 1 each time the page opens. Better rules later also improve old services, and a wrong guess never loses anything.

## Rules for working out segments

A segment runs from when its timer starts until a different one starts, or the service ends. Pausing or clearing the stage doesn't stop it: the real time is still passing. (Until 29 December 2026 clearing did end it. The two "Cleared" rows below are for those older logs.)

| What happened | What the log does |
|---|---|
| Minutes added or taken off, or the timer edited while running | Same segment. Planned length stays; the change is noted |
| Undo | The tap never counted. The segment before it carries on unbroken |
| Another timer started, then back within 20 seconds | A mis-tap. The time goes to the segment it interrupted |
| Another timer started, then a third within 20 seconds | Skipped past. No segment; its seconds go to the next one |
| Cleared, then the same timer started within 2 minutes | One segment, including the gap. The restart is noted |
| Cleared, then a different timer started | The first ends at the clear. The gap is listed as "No timer" if over 30 seconds |
| Back to an earlier segment after a real one | One row with both parts added up, marked "in 2 parts" |
| Same timer tapped again while running | Same segment, timer restarted. Total time keeps counting |
| Really short segments (planned under a minute) | The 20 second rule shrinks to a third of the planned length |
| Program restarted or updated | Carries on. The log is on disk |

Anything folded away stays visible under "What happened", so nobody has to trust the guesses.

## Which service

- A service starts at the first timer after 2 hours without one, and ends at End service, or 2 hours after the last tap.
- It takes its name and start time from the loaded run sheet. Without one it uses the date.
- Two services on one day split when a run sheet is loaded again, or at the 2 hour gap.

## Changes needed

- **Reading the PDF:** also keep each item's planned start time and the service date, which are dropped today. This gives "finished 4:10 late".
- **`log.go`:** the list of taps, one file per service in `%AppData%\BackstageTimer\log\`, written in the background so it can't slow the bar.
- **`segments.go`:** the rules above, as one function with no clock or disk, so each row of the table is a test.
- **`/log` page:** the summary, reached from the display setup panel, so the main phone page doesn't change.
- Keep a year of services, then drop the oldest.

## Order

1. Record taps. Useful at once, because services are then kept for later steps.
2. Work out segments, tested with the table above and a made-up service.
3. The page.
4. Tunnel safety: the refusal and the sign-in message. Must be done before the tunnel is switched on.

## Limits

- It knows what was tapped, not what happened on stage. If someone taps late, the log is late.
- It can't say who tapped, because phones don't log in.

## Away from church: Cloudflare Tunnel

Reuben may put a Cloudflare Tunnel in front of the app, for reading the log and for controlling timers (decided 27 December 2026). The log works on the church WiFi without it.

**The app has no PIN, so the tunnel must have a login.** Without one, anyone with the address could change timers mid-service.

Set up in Cloudflare (Reuben):

- A domain on Cloudflare. Its throwaway tunnel addresses can't have a login.
- Cloudflare Access on the address, allowing named email addresses, which get a code by email. Set the login to last a month, the longest it allows; the default is a day.
- In the tunnel's settings, turn on **Protect with Access**, so the backstage PC refuses anything that hasn't logged in.
- Point the tunnel at `http://localhost:80`, or the port shown in the tray menu if it's different.

Built into the app:

- Refuse any request that came through Cloudflare without an Access login, with a message saying the login isn't switched on. This catches a forgotten setting. It is a safety net, not the lock: Access and the tunnel do the real checking.
- When a login runs out, say so and offer to sign in again. Without this the phone page would wrongly blame the WiFi. Access answers 401 if requests carry `X-Requested-With: XMLHttpRequest`.
- A **Save** button on the log, because the page can't be reached while the backstage PC is off.

On the day, phones at church should keep using the WiFi address, so a service never depends on the internet.

## Settled

- The log is read in a browser, at church or through the tunnel. No email.
- Items before the service start, such as Background Music, are listed separately and left out of the totals. This is the plan's choice; Reuben can change it.
