# Service log: plan

Status: proposed 27 December 2026. Not built. Waiting for Reuben's answers at the end.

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
- Tap a segment to see its changes. The full list of taps is underneath, for anything the summary gets wrong.

## Two layers

1. **What was tapped.** Every start, switch, minute added or taken off, pause, resume, clear, undo, edit and load, with the time. Only ever added to, never rewritten.
2. **What it means.** Segments are worked out from layer 1 each time the page opens. Better rules later also improve old services, and a wrong guess never loses anything.

## Rules for working out segments

A segment runs from when its timer starts until a different one starts, or the bar is cleared for good. Pausing doesn't stop it: the real time is still passing.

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

- A service starts at the first timer after 2 hours without one, and ends at the last clear, or 2 hours after the last tap.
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
4. Sharing, depending on the answer below.

## Limits

- It knows what was tapped, not what happened on stage. If someone taps late, the log is late.
- It can't say who tapped, because phones don't log in.

## Questions for Reuben

1. Where does the team look back at the log: on a phone at church, or somewhere else later in the week? The page only works on the church WiFi, so the second needs a file, a print or an email.
2. Do things before 10:00, such as Background Music and End Rehearsal, belong in the summary? The plan lists them separately, outside the totals.
