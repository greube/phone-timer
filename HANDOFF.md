# EastTimers: handoff

Called Backstage Timer until 27 December 2026. The exe, its data folder, the Windows startup entry and the download link keep the old name on purpose, so updates, saved timers and Start with Windows carry on working.

A Windows program that lays a countdown bar over the backstage display and is controlled from phones on the same WiFi. Timers come from the phone, from Elvanto's own pages, or from a service run PDF printed from Elvanto.

## Start here

1. Build and run the tests (below).
2. Try it on the real backstage PC and a real phone before a service. See "Not tested yet".

## What Reuben asked for

- Overlay a timer on an existing backstage display: a Windows PC with a fullscreen browser window.
- Cover only the red bar at the top. Everything below it must stay visible. `test/display.png` is his screenshot.
- Count down a length, or to a finish time.
- At 5 minutes left, go blue. At zero, go red and count over.
- A few people control it from phones, with no PIN.
- The phone page must be super simple and as clean as possible: a + button, a list of timers to trigger through the service, and each timer editable.
- Keep a log of each service: what went over time, when timers were changed, and true segment times despite mis-taps and quick stops.
- A service report that is easy to read, in colour-coded sections, opened from the main phone page, with Start and Stop buttons and saved as a PDF.
- Maybe reach it from outside church through a Cloudflare Tunnel, including controlling timers.
- Treat each timer as a section of the service, with two clocks: one that times the section and never stops until the next, and the countdown for people on platform. Clear but not intrusive. He picked the running order layout.
- Load the service run from Elvanto. There is no API access, so it reads the PDF that Elvanto prints. See `docs/load-service-run-design.md`.
- Handle many services on different days, easy to switch between, read from Elvanto by a PC that is on 24/7 and isn't the backstage one. See `docs/elvanto-hub-plan.md`.

**Simplicity is the main requirement.** Don't add phone controls that aren't needed mid-service.

## What exists

One Go program, no installer, no runtime dependencies.

| File | What it does |
|---|---|
| `timer.go` | Timer and saved-list logic, undo, saving to disk, choosing what the bar shows |
| `update.go` | Finds and installs a new version from GitHub |
| `services.go` | The services from Elvanto: each one's timers, which one phones open on, plan changes |
| `elvanto.go` | Reads services through a signed-in Edge or Chrome window (chromedp) |
| `assets/elvanto.js` | What to read on Elvanto's pages. The only file that knows their layout |
| `assets/elvanto.html` | The setup page, only open to the PC itself |
| `elvantotest/` | The test program that came first. Still timing how long a login lasts |
| `link.go`, `assets/link.html` | One PC showing the bar for another, and its setup page |
| `log.go` | Records every tap, one file per service |
| `segments.go` | Works out the sections (segments in the code) from the taps. All the mis-tap and quick-stop rules |
| `report.go` | Draws the service report as a PDF (go-pdf/fpdf) |
| `timing.go` | Records how long each update of the bar takes, shown at `/timing` |
| `render.go` | Draws the bar as an image (embedded fonts) |
| `server.go` | Serves the phone page and API |
| `main_windows.go` | Overlay window, tray icon, screens, start with Windows |
| `main_other.go` | Server only, for testing on Linux or Mac |
| `assets/phone.html` | The whole phone page, no build step |
| `assets/log.html` | The service report page |
| `assets/icon.svg`, `icon-*.png`, `app.webmanifest` | Home screen icon and name. The PNGs, and `winres/icon.png`, are drawn from the SVG |
| `assets/runsheet.js` | Reads the service run PDF. The only file that knows its layout |
| `assets/pdf/` | pdf.js 4.10.38, legacy build, Apache 2.0. Unmodified |
| `timer_test.go`, `load_test.go`, `speed_test.go`, `update_test.go`, `log_test.go`, `segments_test.go`, `report_test.go`, `sections_test.go`, `services_test.go`, `link_test.go`, `test/` | Tests |
| `winres/`, `rsrc_windows_amd64.syso` | Icon, version info, DPI manifest |

### Behaviour to keep

- The bar covers the top 30% of the screen, which matches the red bar in the screenshot. Height and screen are adjustable from the phone. With two or more screens, it defaults to the second.
- The window is always on top, click-through and never takes focus. It is hidden when no timer is set, so the original bar shows again.
- Green while running, blue (`#0050B4`) from 5 minutes left, grey when paused, red (`#CC0000`) from zero. A timer of 5 minutes or less is blue from the start. Overtime reads `-03:14`, matching the existing display. The green is a guess: Reuben hasn't said what colour his bar is before it goes over.
- Finish times use the PC's clock, not the phone's. A time up to an hour ago starts in overtime; anything older means tomorrow. Finish-time timers can't be paused.
- **Two clocks.** Tapping a timer starts a section: its section clock counts up and its countdown goes on stage. Pause, Clear, −1 and +1 only touch the stage. The section clock stops when another section starts, at **End service**, or from its own menu.
- **The section clock's menu.** Tap the section time: **Pause section time**, **Start again from 0:00** and **Clear this section**. Reuben chose this over always-visible buttons, so it can't be mixed up with the stage's Pause and Clear. While it's paused, **Resume** is always in sight. The report leaves paused time out of the section but says how long it was. Clear stops both clocks, leaves all of that section out of the totals and keeps the service going. Undo works for each. In the log these are `hold`, `go`, `again` and `drop`. A section of under 20 seconds whose buttons were used isn't treated as skipped past.
- The phone's list is the running order. The section going on now opens up in place, finished ones show how they went, and the button at the bottom moves on. `sectionNow` in `log.go` works these out with the report's own rules, so the phone and the report always agree.
- A timer with no length starts its section and leaves the stage empty.
- Clear hides the countdown, which carries on out of sight until **Show on stage again**.
- After End service, the next tap opens a new report.
- Moving on, ending or deleting can be undone for 5 seconds. Undo gives the time back to both clocks.
- Editing the timer that is on screen updates it live. Changing a length shifts the remaining time by the difference.
- Taking a minute off never pushes a running countdown past zero.
- The list, settings and running timer are saved in `%AppData%\BackstageTimer\state.json` and survive a restart. A timer more than 2 hours over is dropped on start.
- Uses port 80, falling back to 8090, 8091, then 8092.

### Loading a service run

- An item is a line with a start time, a length and a name. Lengths are `16` (minutes), `1:25` or `1:05:00`.
- The person after the last ` - ` and the song key in `[ ]` are dropped, so the bar shows a short name. A name that itself ends in ` - something` loses that part.
- Songs that follow each other load as one timer, with their lengths added up: `Song set 1`, `Song set 2` and so on. The phone and the report list the songs under the name; the bar on stage doesn't. A song on its own keeps its name. Songs are recognised from the Songs list at the end of the PDF, or by a key in `[ ]`.
- Any other item with length `0` has none: it is listed, and can still be started or given one.
- Loading replaces untouched timers from the last load. Timers people added or edited stay, and so does the countdown on screen.

### Service report

- The page is `/log`, opened with the **Service report** button on the main phone page. It has **Start**, **Stop** and **Save as PDF**.
- Start opens a new report. A section already going is counted from then. Stop ends the report and leaves the section and the stage alone; after it, nothing is recorded until someone taps Start.
- If nobody taps Start, the first timer starts the report. That holds after a Stop too, once 2 hours have passed or a run sheet for another service that day is loaded. Without this, one forgotten tap would lose a service.
- Red is over, green on time (within 30 seconds), blue under, amber a change or still running. The words always say the same as the colour. `sumUp` in `segments.go` decides, for the page and the PDF alike.
- `log.go` only adds lines to `%AppData%\BackstageTimer\log\`, one file per service, kept for a year. `segments.go` works out the summary each time the page opens, so better rules also improve old services.
- "Over" compares with the run sheet, not with the changed timer. The rules and the reasons for them are in `docs/service-log-plan.md`.
- A new service starts with the first timer after 2 hours without a tap, or after loading a run sheet with a different date or start time.

### Cloudflare Tunnel

- The app has no PIN. A tunnel must have Cloudflare Access in front, with **Protect with Access** on. The steps are in `docs/service-log-plan.md`.
- `needLogin` in `server.go` refuses anything that came through Cloudflare without an Access login. It only checks that the login header is there, not that it is genuine, so it is a safety net and not the lock.

### Before the service

Items from Elvanto or a PDF that start before the service does count down to a time: 9:40 for 10 minutes counts to 9:50, however late somebody taps it. From the service start on, items count down their length. An item before the service with no length stays that way. If the service time isn't known, everything uses its length. `doneBy` in `services.go` decides, and `doneBy` in `assets/runsheet.js` shows the same before loading.

### Services from Elvanto

- Set up from the tray: **Elvanto**. The page only opens on the PC itself, never on a phone or through a tunnel.
- The person signs in, in a browser window with its own profile (`%LocalAppData%\EastTimers\elvanto`). The program never sees the password or codes. It opens the services list and the plans, and turns the list's pages. It types nothing and presses nothing else.
- If the browser won't open, it tries a second way (a local port instead of a pipe). The setup page then shows why, with **Show the details**. On 29 December 2026 the window opened and vanished on Reuben's laptop until EastTimers was quit and reopened. A browser left over from before, even one with no window, does this, so `leftover_windows.go` closes any that use EastTimers' own profile first. Not confirmed as the cause on that laptop.
- Quitting can take 5 seconds while Edge closes. A copy opened in that time used to exit silently, so EastTimers came up "every 2nd time"; now it waits. What happened with the browser is kept across restarts in `elvanto-details.txt`, beside the settings, and shown at `/elvanto/details`.
- Signed in means Elvanto's side menu (`.admin-menu`) is on the page. Until then the window is only looked at, never moved: the first version took the 2FA page for signed in and sent people back to the start.
- It reads the next 4 weeks at the chosen location every 15 minutes, or every 5 on the day of a service.
- With no services, the phone page is as it was. With some, the title is the service: tap it to pick another. It opens on the one going on, or the next: from an hour before it starts until it's ended, or 4 hours after its start.
- Each service has its own timers, and its own report. **Other timers** holds the ones that aren't from Elvanto, including a loaded PDF.
- A plan that changes in Elvanto goes straight in until the service starts. After that phones offer **Update**. Timers people added or edited always stay.
- When it can't read Elvanto, the last plans stay. Phones say so at once if somebody has to sign in, and after an hour for anything else.
- Same naming as the PDF: songs that follow each other become "Song set 1", with their lengths added up. Reuben asked for this on 29 December 2026, after seeing a plan where every song had its own length.
- Services are forgotten after a day. Their reports stay.

### Two PCs

- The PC that is always on runs everything. On the backstage PC, tray, **Link to another PC**, and type the other one's phone link. It then only shows the bar.
- The linked PC asks for the state like a phone does and counts on its own clock from the time left. The two clocks needn't agree. If the connection drops, it keeps counting and catches up when it's back.
- The PC that runs everything doesn't show the bar itself while another one does, or for 30 days after last hearing from it. Unlinking ends that at once.
- **Display setup** on the phone is about the linked PC's screens. Phones say so if it can't be reached while a section is on.
- Phones that open the linked PC's old address are sent on to the other one. Its own reports stay on it, and can be opened again after unlinking.
- Linking ends whatever was going on at the backstage PC, and gives the other PC its bar height and screen.
- Both need this version or newer, and each is updated from its own tray. A tunnel should point at the PC that runs everything.
- The link is an address, so the always-on PC needs a fixed one on the WiFi.

### Updating and restarting

- The tray menu has **Update** and **Restart**. Update asks first, downloads, checks the download, swaps the exe and starts the new one. The running timer carries on.
- New versions come from `BackstageTimer.exe` on the `download` branch. To release one, commit the new exe there. Any difference from the running exe counts as a new version.
- The repo has to be public for this, because the PC has no GitHub login.
- The old exe stays beside the new one as `BackstageTimer (previous).exe`. To go back, quit, then run that one.
- Anyone who can push to the `download` branch can put a program on the backstage PC. Keep that to people you trust.

### Keeping time

- `run` in `main_windows.go` wakes when the clock text is due to change, or at once when a phone changes something. The next second is drawn ahead of time.
- The window thread only hands finished pictures to Windows (`UpdateLayeredWindow`). Keep network, disk and drawing off it.
- Saving to disk happens in the background.
- The program asks Windows for high priority and no power throttling.
- If the bar ever looks slow, open `/timing` on the phone link: it shows which step took long, and when.

### API

`GET /api/state` returns everything. With `?after=` and the last `ver`, it answers at the next change or after 2 seconds, so phones see changes at once. `?service=` picks the service whose timers it returns; without it, the one going on or next. Actions are `POST /api/{action}` with `Content-Type: application/json`; that header is required because it stops other websites from triggering actions.

| Action | Body |
|---|---|
| `save` | `id` (empty for new), `label`, `kind` (`length` or `time`), `seconds`, `at` (`HH:MM`), `index` (-1 for the end) |
| `load` | `items`: a list of `label`, `seconds` and `at` (`HH:MM:SS`); `sheet`: `name`, `date` and `at`, or null |
| `start`, `delete` | `id` |
| `move` | `id`, `by` (-1 or 1) |
| `adjust` | `seconds` |
| `take-plan` | `id` of the service: accept the plan that changed after it started |
| `elvanto` | `on`, `address`, `place`. Only from the PC itself |
| `display-gone` | `{}`: the linked PC no longer shows the bar |
| `pause`, `resume`, `clear` (hides the countdown), `show`, `end` (ends the service), `undo`, `report-start`, `report-stop` | `{}` |
| `settings` | `screen` (0 for automatic, otherwise 1-based), `height` (percent) |

`GET /api/log` returns `ids`, newest first, and `recording`, the one being recorded or empty. With `?id=` it returns one, worked out. `GET /api/report.pdf?id=` returns it as a PDF.

### Build and test

```bash
go vet . && go test .
# Windows program (from any OS)
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -H windowsgui" -o BackstageTimer.exe .
# Phone page, end to end (Linux or Mac)
go build -o /tmp/srv . && python3 test/phone_test.py /tmp/srv /path/to/chrome
python3 test/load_test.py /tmp/srv /path/to/chrome              # loading a made-up service run
python3 test/load_test.py /tmp/srv /path/to/chrome real.pdf     # print what it reads from a real one
python3 test/log_page_test.py /tmp/srv /path/to/chrome          # the service report page
python3 test/section_test.py /tmp/srv /path/to/chrome           # the running order and its two clocks
python3 test/elvanto_test.py /tmp/srv /path/to/chrome          # reading Elvanto, against a stand-in
python3 test/link_test.py /tmp/srv /path/to/chrome             # one PC showing the bar for another
# How fast the bar reacts, under wine (needs python-xlib)
test/speed_test.sh BackstageTimer.exe
# The exe under wine (Linux, optional)
test/wine_test.sh BackstageTimer.exe test/display.png
```

In PowerShell, set `$env:CGO_ENABLED=0` first and run the same `go build` without the variables in front. Quit the running copy from its tray icon before replacing the exe. Only regenerate the `.syso` (`go-winres make --arch amd64`) if the icon or version changes.

### Tested on the real PC

Reuben confirmed on 27 December 2026 that the bar ticks every second. Before the speed work it skipped seconds there, which never happened under wine.

### Not tested yet

- Two real PCs linked over the church network, including Windows Firewall. Tested with the exe under wine linked to a Linux copy on the same machine.
- More of the real Elvanto. On Reuben's laptop (29 December 2026), signing in with 2FA worked and the plan matched. The stand-in copies the page structure noted on 29 December 2026. A plan with headings or items with no length hasn't been seen.
- The Elvanto browser window on Windows: minimising, closing on Quit and Restart, and staying signed in after a restart.
- Update and Restart on a real PC. Tested under wine with a stand-in for GitHub, and the download alone against the real repo.
- The running order and its two clocks on a real PC or phone. A test on 29 December 2026 was blocked, see below.
- Adding it to a real home screen, and saving a PDF when opened from there. On Android over plain HTTP it is a shortcut that opens in the browser; full screen needs HTTPS, which a tunnel gives.
- The service report through a real service, and saving the PDF on a real phone.
- A real Cloudflare Tunnel. Only the headers it is expected to send were tested.
- More than one screen, display scaling, the tray menu, Start with Windows, and the Windows Firewall prompt.
- A real phone, including picking the PDF. The page was tested in phone-sized Chrome, not iPhone Safari. The PDF reader needs a fairly recent phone browser.
- The load feature under wine. An Elvanto plan with headings, or with names long enough to wrap: the one real PDF so far had neither.

### Smart App Control

On 29 December 2026 Windows 11's Smart App Control blocked `BackstageTimer.exe` on Reuben's laptop (Code Integrity events 3077 and 3033), because the exe isn't signed. It has no exception for a single app. `ElvantoTest.exe` isn't signed either but was let through, so don't count on that. A PC with it switched on needs a signed exe. If an update is blocked, `update` puts the old exe back.

SignPath Foundation signs open-source projects for free, but not one like this yet. [Its terms](https://signpath.org/terms) want an open-source licence, a published release, an automated build and "a certain verifiable reputation". Reuben chose to switch Smart App Control off on his laptop instead.

## Dropped

Using the Elvanto API (no access), and following Elvanto Live with a browser add-on.

## Question for Reuben

What colour is the display's bar before it goes over time? The green is a guess.
