# Load a service run: design

Approved by Reuben on 27 December 2026. Replaces the Elvanto sections of HANDOFF.md.

**Why:** there is no Elvanto API access, and typing the timers in before each service is a chore.
**Not doing:** the API, following Elvanto Live, the browser add-on.

## What people do

Print the plan to PDF in Elvanto. On the phone: +, **Load service run**, pick the PDF, check the preview, **Load**.

## Rules

- Items before the service starts count down to when they should finish, not for their length (Reuben, 29 December 2026).
- Songs that follow each other load as one timer, `Song set 1`, with their lengths added up and their names listed under it on the phone and in the report (Reuben, after the first version).
- Headings are skipped. Other items with no length are listed but can't start a countdown; tapping one opens it to set a length.
- Loading never changes the countdown on screen, or timers people added or edited.
- Loading again replaces the untouched timers from the last load, in the same place in the list.
- An edited timer is kept, and the plan's version is loaded beside it. Hiding the plan's version could leave last week's edit in place unnoticed.
- The person and song key are left off the name, so the bar stays short.
- Lengths are kept to the second. Old `state.json` files are converted.
- If the PDF can't be read, say so and change nothing.

## Approaches

- **PDF (picked):** one file, no retyping.
- **Paste text:** fiddly on a phone, layout can scramble. The fallback if the PDF reads badly.
- **Photo:** too easy to misread a time.

## How

- The phone reads the PDF with pdf.js, which is built into the exe, so it needs no internet and a bad file can't stall the backstage PC.
- `assets/runsheet.js` turns the PDF's text into items. It is the only file that knows the layout.
- `POST /api/load` takes `items` (`label`, `seconds`) and applies the rules above.
- `plan` on a saved timer marks it as loaded and untouched. Changing it clears the mark.
