# Dye House Recipe System

Repeats a colour shade from one dye lot to the next. It is for dye houses that dye fabric, yarn or garments in batches and want approved recipes, correct weighing and a measured colour instead of a memory of how it was done last time.

**Status:** compiled with Go 1.27.5 and checked on Windows on 22 December 2026 by an automated run
through its pages, forms and API with test data, and by unit tests of the colour calculations. It has not been used in production and was not
tested with a real spectrophotometer, scale or dispenser: try it with your own shades and devices first.

## Features

- **Shades** with an L\*a\*b\* standard, a tolerance and a formula: CMC (2:1), CIEDE2000 or CIELAB distance. Single entry or CSV import.
- **Recipe versions** in % on weight of fabric and g/L. A version is approved only after a laboratory dip within tolerance.
- **Weighing list** for each dye lot, calculated from load, liquor ratio, machine factor and the strength of the dye lot in stock.
- **Weighing control**: wrong lot, expired lot, weight out of tolerance and missing stock are refused, with the amount to add or take out.
- **Same lot first**: the stock lots of the last released dye lot are offered first.
- **Colour check** at several places: difference to the standard, direction in words, and levelness.
- **Calculated correction** when a lot is off shade, from the effect of each dye measured in the laboratory.
- **What has changed** since the last good lot: recipe, machine, liquor ratio, load and material lots.
- **Repeatability** of each shade: scatter between lots, offset from the standard, and a picture in a\* and b\*.
- **Clean machine rule**: no light shade after a dark one without a recorded cleaning.
- **Temperature programs** with dosing stages, a drawn curve and a printed dye ticket.
- **Reports**: right first time, corrections and their cost, material use, with CSV export.

## How it works

1. A colour lead enters the shade with its standard, writes a draft recipe and enters the laboratory dips.
2. When the last dip is within tolerance, the lead approves the version. It can no longer change; an improvement is a new version.
3. A dyer plans a dye lot with shade, load and machine. The approved recipe is copied into a weighing list.
4. The dyer weighs each material from an approved stock lot. The list shows the weight for the strength of that lot.
5. The lot starts when everything is weighed and the machine is free and clean enough. The dyer selects the program on the machine controller; this program does not control it.
6. After dyeing, the dry fabric is measured at several places. In tolerance, the dyer releases it. Out of tolerance, a colour lead orders a correction, releases it with a reason or rejects it.
7. If a correction shows that the recipe itself is wrong, one button makes a new draft version with the added dye.

<!-- included -->
## Included in the application

- Setup page that creates the first administrator with a one-time code from the console
- Users with four roles, password change and an administrator page to manage them
- API tokens with their own role, which can be revoked at any time
- Audit trail of changes, with who, when and what
- Download of a backup of all records from the browser
- Pages that adapt to phones, tablets and wide screens, and a print layout
- One program file with all pages inside: no database server, no Node.js, no Docker, no third-party packages
<!-- /included -->

## Run

Needs Go 1.24 or later and nothing else.

    go run .

Open http://127.0.0.1:8071 and enter the setup code printed in the terminal.

| Variable | Default | Meaning |
|---|---|---|
| `ADDR` | `127.0.0.1:8071` | listen address |
| `DATA_DIR` | `data` | data folder; one running copy per folder |
| `TLS_CERT`, `TLS_KEY` | – | serve HTTPS |
| `COOKIE_SECURE` | – | set to `true` behind an HTTPS proxy |

## Set up

1. Under Settings, set the limits for dark and light shades, the number of measured places, and the weighing tolerances. The values at the start are only examples.
2. Add machines with their load and liquor range. Start with a dye factor of 100 % and change it when bulk lots of a machine are always too deep or too light.
3. Add dyes and chemicals, receive their lots and approve each lot with its strength.
4. Add the temperature programs. Number the points where material is added.
5. Add shades, or import them. Always note the measuring conditions.
6. For each dye in a recipe, dye once with 10 % more and enter how L\*, a\* and b\* moved. Without these values no correction is calculated.

## Rules and formulas

- Dye in g = fabric kg × % × 10 × machine factor / 100, then × 100 / strength of the lot.
- Chemical in g = fabric kg × liquor ratio × g/L, then × 100 / strength of the lot.
- The liquor ratio may differ from the recipe only by the percentage in Settings.
- ΔE CMC(2:1) uses the published CMC formula with l = 2 and c = 1; ΔE 2000 uses CIEDE2000 with all weights 1. The CIEDE2000 calculation is tested with published test pairs.
- A lot is compared by the mean of its measured places. Levelness is the largest difference between any two places. Both are compared after rounding to two decimals.
- Correction: additions of up to three dyes that make the remaining distance √(ΔL\*² + Δa\*² + Δb\*²) smallest, by least squares and without negative amounts. The effect of dye is taken as a straight line. Above 30 % of the recipe the page warns.
- Scatter = mean colour difference of the released lots from their own mean colour (MCDM). Offset = difference of that mean from the standard.
- Right first time = lots released in tolerance without a correction / all lots released or rejected × 100.
- A change of a draft recipe makes its earlier dips invalid.
- Undoing a weighing puts the material back into stock. Cancelling a dye lot does not.

<!-- pages -->
## Pages

| Page | Address | Lowest role |
|---|---|---|
| Dye house today | `/dashboard` | Viewer |
| Dye lots | `/batches` | Viewer |
| Shades and recipes | `/shades` | Viewer |
| Dyes and chemicals | `/materials` | Viewer |
| Programs | `/programs` | Viewer |
| Machines | `/machines` | Viewer |
| Compare colours | `/compare` | Viewer |
| Reports | `/reports` | Viewer |
| Settings | `/settings` | Colour lead |
| Users | `/admin/users` | Administrator |
| API tokens | `/admin/tokens` | Administrator |
| Audit trail | `/admin/audit` | Administrator |
| Download backup | `/admin/backup` | Administrator |
| Public start page | `/` | none |
| Health check | `/healthz` | none |
<!-- /pages -->

## Roles

| Role | Can do |
|---|---|
| Viewer | see everything, compare colours, export |
| Dyer | plan, weigh, start and end dye lots, measure, release in tolerance, receive material, enter laboratory dips |
| Colour lead | also shades, recipes, approval, corrections, release out of tolerance, rejection, material strength, machines, programs and settings |
| Administrator | also users, API tokens and backup |

## API

A dispenser or a scale program reads the weighing list and reports each weight. A colour measuring program sends L\*a\*b\* values. Create a token with the role Dyer under API tokens.

    curl -H "Authorization: Bearer TOKEN" http://127.0.0.1:8071/api/v1/batches/D-101

    curl -X POST -H "Authorization: Bearer TOKEN" -H "Content-Type: application/json" \
      -d '{"material":"R-RED","lot":"R-77","grams":570.6}' \
      http://127.0.0.1:8071/api/v1/batches/D-101/weighings

    curl -X POST -H "Authorization: Bearer TOKEN" -H "Content-Type: application/json" \
      -d '{"places":[{"l":22.1,"a":1.1,"b":-14.1},{"l":22.2,"a":1,"b":-14},{"l":22,"a":1.1,"b":-14.2}]}' \
      http://127.0.0.1:8071/api/v1/batches/D-101/measurements

Refused values return status 422 with the reason in `error`.

<!-- endpoints -->
### All API endpoints

| Method | Address | Lowest role |
|---|---|---|
| GET | `/api/v1/shades` | Viewer |
| GET | `/api/v1/batches/{code}` | Viewer |
| POST | `/api/v1/batches/{code}/weighings` | Dyer |
| POST | `/api/v1/batches/{code}/measurements` | Dyer |
<!-- /endpoints -->

## Limits

- It does not predict a recipe from reflectance curves. The first recipe comes from your laboratory or your colour matching software.
- It works with L\*a\*b\* under one illuminant and does not detect metamerism. Check a second light yourself.
- It has no driver for an instrument, scale, dispenser or machine controller. Devices connect through the API or by typing.
- It does not control temperature, pumps or dosing, and it is not a safety function. Follow the safety data sheets of dyes and chemicals.
- Colours on the screen are approximate and must not be used to judge a shade.
- Fastness tests, waste water and energy are not included.
- One dye lot is one machine load. Lots that are split over several machines are planned separately.

<!-- zenvosoft -->
## Data and security

- Data is stored in the data folder. Every change is written to disk before it is confirmed, and replayed after a crash.
- Passwords are stored as salted PBKDF2-SHA256 hashes with 600,000 rounds. API tokens are stored as hashes only.
- Sign-in is blocked for a few minutes after repeated wrong passwords, and sessions end after 12 hours.
- Forms are protected against cross-site requests, and pages are sent with a content security policy.
- The server listens on this computer only until you change `ADDR`. Turn on HTTPS before you use it over a network.
- To restore the records, save the backup as `snapshot.json` in an empty data folder and start the application. Files that the application keeps outside its records, where it has any, must be copied separately.

## Project layout

    main.go                 settings and start
    internal/domain/        records, business rules and calculations
    internal/handlers/      pages, forms, CSV exports and JSON API
    internal/platform/      storage, sign-in, audit trail and web server
    ui/templates/           HTML pages
    ui/static/              styles

Build one program file with `go build -trimpath -o bin/ .`

## About Zenvosoft

[Zenvosoft](https://www.zenvosoft.com) provides engineering and technology services for small and medium
businesses, with 20+ years of experience in software, automation and IT projects. We start with the work
your team does today, agree on a measurable result, and hand over code and documentation your team can maintain.

**What we do**

- [AI engineering](https://www.zenvosoft.com/services/ai-solutions)
- [Factory automation](https://www.zenvosoft.com/services/factory-automation)
- [Custom software](https://www.zenvosoft.com/services/custom-software-development)
- [Business automation](https://www.zenvosoft.com/services/business-process-automation)
- [Cloud and DevOps](https://www.zenvosoft.com/services/cloud-devops)
- [Data and analytics](https://www.zenvosoft.com/services/data-engineering-analytics)
- [Managed IT and security](https://www.zenvosoft.com/services/managed-it-cybersecurity)
- [Digital platforms](https://www.zenvosoft.com/services/commerce-digital-platforms)
- [SEO, technical SEO and AEO](https://www.zenvosoft.com/services/seo-technical-seo-aeo)

## Contact

Do you want this application adapted to your site, connected to your machines or ERP, or installed for you?

- Contact page: https://www.zenvosoft.com/contact
- Email: [hello@zenvosoft.com](mailto:hello@zenvosoft.com)
- Website: https://www.zenvosoft.com

## Contributors

Designed, written and maintained by **Zenvosoft**.

Copyright 2026 Zenvosoft.
<!-- /zenvosoft -->
