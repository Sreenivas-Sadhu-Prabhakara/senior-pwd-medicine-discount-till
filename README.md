# Senior/PWD Medicine Discount Till & Purchase Booklet Register

A free, offline, single-binary till for Philippine drugstores. It works out the senior citizen and
PWD 20% discount and VAT exemption on medicines in the order the BIR prescribes. It prints a working
slip and the purchase-booklet line, and keeps an append-only, hash-chained register of those sales.
The register rolls up into the monthly and yearly figures your bookkeeper deducts.

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)**, open-source tools for micro and
small businesses in India and the Philippines.
Explainer: <https://sreenivas-sadhu-prabhakara.github.io/senior-pwd-medicine-discount-till/>

## What it does

```
VAT-registered drugstore, one medicine, shelf price ₱1,120.00
  Shelf price (VAT included)        1,120.00
  Less VAT 1,120 / 1.12              -120.00   the sale is VAT-exempt
  Less 20% of 1,000.00               -200.00
  Amount due                           800.00
Not VAT-registered, or a medicine already VAT-exempt: 1,120.00 less 20% = 896.00
```

- **Till.** Buyer category (senior or PWD, one 20% only), the ID shown, ID number, name, booklet,
  your invoice number and date, and the medicines. Each medicine has quantity, shelf price, Rx or
  OTC, already-VAT-exempt, an optional promo price and the supplier's share of the discount. The
  sale is worked out as you type, every step is shown, and every problem is listed at once.
- **No stacking.** On a promo item the buyer gets the promo or the 20%, whichever leaves less to
  pay. A promo line is recorded as a regular sale at the promo price, with nothing to deduct.
- **Refusals that match the rules.** A sale with no name, no ID number or no invoice number is
  refused, because the deduction would be. A PWD sale without the booklet is refused while the
  "require booklet from PWD buyers" setting is on (the default). A prescription medicine without
  the doctor's name, PRC licence number and prescription date is refused. So is an invoice date in
  the future, or an invoice number already used (`SI-0012`, `si 0012` and `SI0012` count as one).
- **Look-alikes.** The till warns when an ID number was recorded before under another name, when a
  name was recorded with another ID, or when one ID was used under the other category.
- **Slip and booklet line.** A plain-text slip, printable, headed "NOT AN INVOICE. NOT AN OFFICIAL
  RECEIPT. NOT A BIR E-INVOICE." (the last line is dropped once you tick that you hold an
  e-invoicing permit). It is followed by one booklet line per discounted medicine to copy into the
  buyer's purchase booklet.
- **Append-only register.** There is no edit and no delete. A correction is a new entry that
  supersedes the old one, and a void records its reason. The old entry stays, visibly marked.
  Recording time (set by the till) and invoice date (typed) are separate fields, and an entry made
  after its invoice date is flagged. Each entry snapshots the rates, rules and pharmacy details it
  was worked out under, so a later settings change never restates a past sale.
- **Tamper-evident.** Each entry holds the SHA-256 of the previous entry's hash plus its own content,
  under the version tag `msme698-entry-v1`. "Check the register's hash chain" re-walks it and names
  the first entry that was changed, removed or reordered. A broken chain also shows a red banner on
  every page load.
- **Deduction schedule.** For each month of invoice date: senior and PWD sales and discounts, VAT
  exempted, supplier share and the deductible amount, plus a year total. Every figure is derived by
  replaying the register, and nothing is stored. Each month also shows how many sales were recorded
  after the month ended, how many were voided or superseded, and how many lines were sold at promo.
  The register for a month or a year downloads as CSV, one row per discounted medicine.

All money is integer centavos. Each step rounds once, half away from zero, to the centavo, line by
line. VAT is taken as `gross - round(gross / 1.12)`, so the parts add back exactly. Typed amounts
accept a comma only as a well-formed thousands separator (`1,120.00`, `1,00,000`). Anything else,
such as `1,12` or `80,50`, is refused and the message quotes what was typed.

## Who it's for

Drugstores, botika and pharmacy counters in the Philippines, run by the pharmacist or cashier who
has to get a senior's or PWD's medicine price right at the counter, and by the bookkeeper who needs
the register behind the deduction.

## The named rules it implements

| Rule | What the tool does with it | Source (checked) |
|---|---|---|
| RA 9994 s.4(a) (seniors), RA 10754 (PWD) | 20% discount and VAT exemption on medicines; one 20% per buyer | <https://lawphil.net/statutes/repacts/ra2010/ra_9994_2010.html>, <https://lawphil.net/statutes/repacts/ra2016/ra_10754_2016.html> (law check of 22 Dec 2026) |
| BIR RR 5-2017 | VAT out first, then 20%; non-VAT seller 20% off the shelf price. Worked examples ₱1,120 → ₱800 and ₱896 are unit tests. Name, ID number, gross, discount, date and invoice number kept per sale | <https://ncda.gov.ph/disability-laws/implementing-rules-and-regulations-irr/revenue-regulations-no-5-2017-rules-and-regulations-implementing-republic-act-no-10754/> (law check of 22 Dec 2026) |
| NIRC s.106: 12% VAT | Default VAT rate, editable in Settings and snapshotted per sale | the RR 5-2017 example above uses it |
| BIR RR 7-2026 (13 Oct 2026) | Where a supplier shares the discount, only the drugstore's own share is deductible | <https://www.aureadalaw.com/post/bir-rr-no-7-2026-senior-citizen-discount-deduction-limited-to-your-share-of-the-burden> (secondary article, read 29 Dec 2026; regulation text not read) |
| No stacking with a promo (SC ruling, 14 Oct 2026) | Promo or 20%, whichever leaves less to pay | <https://www.aureadalaw.com/post/sc-clarifies-senior-citizen-discounts-promotional-discounts-cannot-be-stacked-with-the-20-statutor> (law check of 22 Dec 2026) |
| DOH AO 2024-0017 / FDA Circular 2025-005 | Booklet optional for seniors; other government IDs accepted; prescription details required for Rx items | <https://www.gmanetwork.com/news/topstories/nation/930737/seniors-can-now-avail-of-medicine-discount-sans-purchase-booklet-doh/story/> (read 29 Dec 2026), <https://kasslypos.com/guides/senior-citizen-pwd-discount-computation> (law check). The FDA circular PDF is a scan and could not be read |
| DOH AO 2017-0008 (PWD booklet) | Booklet required by default for PWD buyers. **Not settled**: no rule dropping it was found, but the search was not complete. A setting turns it off | law check of 22 Dec 2026 |
| RA 11534 (CREATE) s.12: VAT-exempt medicines | A per-medicine tick: no VAT to remove, 20% off the shelf price. The list itself is **not** shipped | <https://mb.com.ph/2026/04/14/bir-expands-vat-free-medicines-list> (RMC 27-2026, search result 29 Dec 2026) |
| RA 11976 (Ease of Paying Taxes) | The invoice is the tax document; the slip says it is not an invoice or an official receipt; taxpayer size is stored | <https://lawphil.net/statutes/repacts/ra2024/ra_11976_2024.html> (law check) |
| BIR e-invoicing (RMC 123-2026) | Every slip says "NOT A BIR E-INVOICE" unless the operator ticks that they hold a permit | <https://www.reyestacandong.com/revenue-memorandum-circular-rmc-no-123-2026/> (law check) |

Every statutory figure is in one file, `internal/medtill/rules.go`, with its source.

## Install and run

```sh
git clone https://github.com/sreenivas-sadhu-prabhakara/senior-pwd-medicine-discount-till.git
cd senior-pwd-medicine-discount-till
go run .                          # then open http://127.0.0.1:8080

go build -o sc-pwd-till .
./sc-pwd-till -addr 127.0.0.1:9000 -data /path/to/register.json

go test ./...                     # the arithmetic, the chain, the schedule, the store, the API
```

Go 1.25 or later, standard library only (`go.mod` has no `require`). The interface is embedded in the
binary.

## Where the data is, and who can read it

One JSON file, `senior-pwd-medicine-discount-till-data.json` beside the binary unless you pass `-data`.
It holds buyers' names and ID numbers, and the fact that a PWD buyer has a disability, which is
sensitive personal information under the Data Privacy Act (RA 10173). The file is written with
mode `0600`, so it is readable by the computer account that runs the till. Anyone with administrator
rights on that computer, and anyone holding a backup copy of the file, can read it as well. Saves are
atomic (temporary file, flush, rename). An empty, cut-off or unreadable file is refused at start-up
rather than opened as an empty register. The till listens on `127.0.0.1` and makes no outbound
connection. Exported file names carry only the period (`sc-pwd-register-2026-12.csv`), never a name or
ID. The register lives on one machine: another device, or another browser on another machine, does
not see it.

## Scope and accuracy: what it does NOT do

- **It is not a point-of-sale system and issues no invoice.** You issue your registered invoice and
  type its number in. The slip, the booklet line, the deduction schedule and the CSV are **this
  tool's own working layouts**, not prescribed BIR forms or the booklet's official columns. Check
  them against the current rules before you rely on them. All of them are defined in
  `internal/medtill/output.go`.
- **It does not know which medicines are VAT-exempt.** The cashier ticks it, from the current FDA/BIR
  list.
- **It does not check an ID card, a prescription's validity, or the prescribed quantity.**
- **The promo comparison** treats a promo line as a regular VATable sale with no statutory discount.
  This is the tool's own reading of "the higher discount applies, not both". Confirm it with your
  accountant.
- **A correction is worked out on today's settings**, not the superseded entry's. That only matters
  if you changed a rate in between, and the slip prints the rates each entry used.
- **Not implemented:** the 5% discount on basic goods (JAO 24-02), withholding tax lines, VAT
  returns, income tax, and any filing.
- The discount is a **deduction from gross income**. Where and how it is claimed is for your
  bookkeeper.
- Nothing here is legal or tax advice. Check the current rules with the BIR, your city or municipal
  OSCA and the NCDA.

Related Open MSME tools, not rebuilt here:
[senior-pwd-discount-compliance-till](https://sreenivas-sadhu-prabhakara.github.io/senior-pwd-discount-compliance-till/)
(restaurants, homestays, tours) and
[bir-receipt-sc-pwd-discount-engine](https://sreenivas-sadhu-prabhakara.github.io/bir-receipt-sc-pwd-discount-engine/)
(food businesses).

## Layout

```
main.go                      flags, embedded interface, loopback server
server.go                    JSON API
store.go                     the data file: atomic save, refuses a damaged file
internal/medtill/money.go    centavos, the one amount parser, half-up rounding
internal/medtill/rules.go    every statutory figure and switch, with sources
internal/medtill/compute.go  validation and the order of operations
internal/medtill/register.go append-only entries, hash chain, voids, corrections
internal/medtill/schedule.go the monthly and yearly deduction schedule
internal/medtill/output.go   slip, booklet line, CSV: the tool's own layouts
web/                         the interface
docs/                        the explainer site
```

MIT licensed.
