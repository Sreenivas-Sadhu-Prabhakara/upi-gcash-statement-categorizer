# UPI / GCash Statement Categorizer

Turns a **bank, UPI, GCash or Maya statement** into categorised books. Import the CSV you downloaded; keyword rules and the corrections you have already made put each line under an income or expense head; every correction teaches the tool that payee, so next month's statement arrives mostly done. Exports a **double-entry journal CSV** your accounting program can import.

One Go binary, nothing outside the standard library. It serves a small web interface on `127.0.0.1` and keeps everything in one local JSON file. It makes no network calls. Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)**: free, open-source tools for micro and small businesses in India and the Philippines.

Explainer: <https://sreenivas-sadhu-prabhakara.github.io/upi-gcash-statement-categorizer/>

## What it does

1. **Reads the file as it actually comes.** The header row is found under whatever preamble the bank printed above it. Columns are recognised by name — Date, Txn Date, Narration, Particulars, Withdrawal, Deposit, Credit, Debit, Dr/Cr, Type, UTR, RRN, Reference No., Payee, Balance — and the mapping is shown back to you. Comma, semicolon and tab separated files all work. Day-first and month-first dates are both read; a column that settles its own order (`25/04/2026` can only be day-first) overrides your setting, and a column that contradicts itself is refused rather than half-dated wrongly.
2. **Works out who each line was with.** From `UPI/DR/403311220099/SHREE PACKAGING/sbi/shreepack@sbi/Covers` it takes the UPI ID and the name, leaving out the reference numbers, the rail words and this month's remark. Those two are the keys everything is remembered under.
3. **Assigns a head**, in this order: what you taught it about that exact payee → a keyword rule → a learned payee whose name is *nearly* the same, offered with its similarity score and marked as wanting confirmation. Each line records which it was, how confident it is, and why.
4. **Learns.** Put one line under a head with *remember this payee* ticked and every other line from them follows at once, in this file and in next month's.
5. **Exports** a journal (two lines per transaction, debit and credit, one voucher number), a categorised transaction list with the reasoning, and a heads summary — for any period.

Importing an overlapping statement again is safe: rows already in the book are skipped, keyed on the reference, or on the day, direction, amount and wording together.

## Who it's for

Bookkeepers and owner-operators in **India** and the **Philippines** who get a monthly statement full of UPI, GCash, Maya and bank lines and have to turn it into books for an accountant or a return. It suits especially the business whose shop account is also the owner's account, where drawings, family transfers and rent sit next to the day's takings.

## The named rules it implements

**None.** This is not a compliance tool: no government requires any particular chart of accounts from a small business, and categorisation is a bookkeeping judgement, not a filing. What the tool contains instead is listed here so you know exactly what it is:

| What | Where it comes from | What it means for you |
| --- | --- | --- |
| The chart of accounts (29 heads) | **This tool's suggestion.** Names an accountant will recognise | Rename, re-kind or delete any of them; a rename follows through to every rule, learned payee and line |
| The four kinds — income, expense, balance sheet, own money moved | Ordinary double-entry bookkeeping | Only income and expense make the income-less-expense figure. A withdrawal, a drawing, an EMI or tax paid over is **not** an expense |
| ~130 starter keyword rules | **This tool's own list** of words that appear on Indian and Philippine narrations | Every one is editable or deletable. Company and utility names appear only because a statement prints them |
| 70% name-similarity threshold | **This tool's convention**, not a standard | A setting. A borrowed head is always reported as wanting confirmation, never as settled |
| Confidence figures (100 / 85 / the score) | **This tool's own scale** for ordering a review list | Not a statistical probability |
| The journal CSV shape | Ordinary double-entry: date, voucher, ledger, debit, credit, narration | What an accounting program's day-book import maps from. Not a vendor's own file format |

No tax rate, threshold, section number, form number or deadline is hard-coded anywhere in this tool, because it computes no tax at all.

## Install and run

```sh
# Go 1.25 or later
go build -o upi-gcash-statement-categorizer .
./upi-gcash-statement-categorizer            # http://127.0.0.1:8080/

# another port or data file
./upi-gcash-statement-categorizer -addr 127.0.0.1:8137 -data ~/books-2026.json

# checks
gofmt -l . && go vet ./... && go test ./...
```

To try it, go to **Import** and load the India or the Philippines example. The files are in [`web/examples/`](web/examples/), and the end-to-end tests import them, so a broken example cannot ship unnoticed. Empty the statement rows again under **Settings**; your heads, rules and learned payees stay.

Layout:

- `main.go`: flags and server start-up.
- `server.go`: the stdlib `net/http` JSON API.
- `store.go`: the one JSON file, written atomically with mode 0600.
- `internal/categorize/`: the pure logic. `money.go` exact amounts in minor units, `date.go` dates and the day-first/month-first decision, `payee.go` who a narration was with and name similarity, `heads.go` the chart of accounts and the starter rules, `book.go` the data model, `engine.go` the categoriser, the learning and the period summary, `csv.go` statement import and de-duplication, `export.go` the three CSV exports.
- `web/`: the embedded interface. `docs/`: the Pages explainer.

## Scope and accuracy

What it does **not** do:

- **No tax of any kind.** It does not compute GST, VAT, percentage tax or income tax, does not split a line into tax and net, and files nothing with anybody. Which head an amount belongs under, and whether it is allowable against your income, is for you and your accountant.
- **No split lines.** One payment covering two heads has to be handled in your accounts; the tool gives a line exactly one head.
- **CSV only.** Not PDF statements, not bank APIs, not screenshots.
- **No invoices or stock.** A payment is matched to a payee, never to a bill, so it cannot tell you which invoice was settled.
- **No reconciliation against sales.** For "did the money for this sale actually arrive?", its sibling [PayMatch](https://github.com/Sreenivas-Sadhu-Prabhakara/paymatch-upi-qr-ph-reconciliation) does that job.
- **Narration parsing is best-effort.** Slash-delimited UPI narrations give a clean payee; other layouts leave it rough, and the tool falls back on the rules and on your corrections. A line that names nobody — `UPI/403215678901/Payment` — teaches nothing, because there would be no key to find it by next month.
- **A one-column amount** with no sign, no Dr/Cr marker and no type column is read as money out, with a warning. Check those.
- **Decimal commas are refused**, not guessed at: a comma is always a thousands separator, so `15.000,00` is rejected.
- **Nothing is inferred from your bank.** The tool connects to no bank, wallet or accounting service, and makes no outbound request of any kind.

Calls made while building, noted for the record:

- Among keyword rules that match, the longer keyword wins and a rule you wrote beats one that shipped — so "GST ON SMS CHARGES" is a bank charge, not a GST payment.
- A correction is never overwritten by any later rule or import.
- Learning never crosses the statement: money out to a name teaches nothing about money in from the same name.
- A refund credited against an expense head reduces that expense rather than counting as income.
- An uncategorised line posts to **Suspense** in the journal, so the export balances against the bank instead of silently dropping a row.
- Money is held in whole paise or centavos from the statement to the export, and never passes through a floating-point number — in Go or in the browser.

## Licence

MIT. See [LICENSE](LICENSE).
