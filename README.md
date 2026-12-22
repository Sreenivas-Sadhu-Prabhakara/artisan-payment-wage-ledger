# Artisan Payment &amp; Wage Ledger

A free, single-binary **append-only wage register** for a craft collective and the panel of makers it pays. Advances handed over, material issued on credit, work taken in at a piece rate, deductions, payments sent — one account per artisan — and then the part that is actually hard: **reconciling those payments against the UPI, GCash or bank payout file the account produced**, so the register and the bank say the same thing.

It runs on your own machine, serves a small web interface from the binary itself, and stores everything in one local JSON file. It makes no outbound network call of any kind.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) · explainer site: <https://sreenivas-sadhu-prabhakara.github.io/artisan-payment-wage-ledger/>

## What it does

A cooperative treasurer paying thirty weavers, or a D2C brand paying a panel of potters, is running thirty small current accounts at once. Each one has yarn or clay going out on credit, a cash advance before a festival, lots coming in at a rate per piece or per metre, and a payout going back the other way — and the payout goes out through UPI or GCash, into a bank statement that names a reference number and nothing else. By the end of a season nobody can say with confidence what any one artisan is owed, and nobody can prove that the eleven transfers in the register are the eleven debits in the account.

- **One account per artisan.** Work received at a piece rate, material issued on credit, cash advances, deductions and payments, in one running balance: *what do we still owe this person today.* A negative balance means the artisan has drawn more than the work received has earned, which is a state a collective needs to be able to see rather than discover.
- **Append-only, and it means it.** A line is written once. Nothing in this tool edits a line and nothing deletes one. A mistake is corrected by a **reversal** — a new line, dated today, carrying the exact negation of the line it cancels, pointing at it by number and carrying your reason — and then the right line goes in afterwards. The statement prints all three.
- **No back-dating.** Three rules, enforced on every line: nothing is dated in the future; nothing is dated further back than the write-up window you set (a month by default); and **nothing can be written behind a payment on that account that still stands**. Once money has gone out on the strength of the register, the lines that justified it are settled.
- **Reconciliation against the payout file.** Load the debits from your bank, your UPI app or GCash as CSV. The tool matches them against the payments in the register, tells you what matched on the reference and what is only a guess, and names everything on either side that did not: a transfer in the register that never left the account, a debit in the account that was never written up, the same reference on two rows, and — the most valuable thing it finds — a reference that matches with **a different amount on each side**.
- **A clean per-artisan statement**, with opening balance, every line in date order, a running balance, the buckets, the minimum-wage check and the withholding position. Prints, or downloads as CSV.
- **Money in whole paise or centavos.** There is no floating-point number anywhere in the arithmetic, in Go or in the browser. An amount typed in is sent as text and parsed once into an integer. A float amount in a hand-edited data file is refused rather than rounded.

### The worked example

Lakshmi, code `LX-04`, on a kalamkari collective's panel. Four lines in March:

```
2026-03-02  material  cotton yarn, 3 kg                             ₹1,250.00
2026-03-03  advance   before the festival                           ₹2,000.00
2026-03-18  piece     2 cotton saree at ₹1,800.00    9 days         ₹3,600.00
2026-03-20  piece     12.25 metre at ₹45.50          2 days           ₹557.38
                                                     still owed       ₹907.38
```

The second lot is the one that matters. 12.25 metres at ₹45.50 is **55,737.5 paise exactly** — half a paisa. The tool multiplies the rate in paise by the quantity in thousandths, divides by a thousand once, and rounds the remainder of exactly half **away from zero**, giving 55,738 paise: **₹557.38**. Half away from zero rather than half down, because rounding a wage down a paisa at a time shorts the worker; and away from zero rather than up, because that makes the rounding symmetric, so reversing a rounded line gives back exactly the figure that was posted. [`TestExtendRounding`](internal/ledger/money_test.go) pins every case by hand.

Set a daily minimum wage of ₹400.00 and the check reads: ₹4,157.38 over 11 declared days is **₹377.94 a day, short by ₹242.62 over the window**. The verdict compares the gross against floor × days — both integers — so no rounding can turn a shortfall into a pass.

## Who it's for

Cooperative and society treasurers, producer-company secretaries, master craftspeople with outworkers, and D2C brands paying a panel of makers — in **India** and the **Philippines**. The ones with twenty or eighty artisans and no accounting department, where the person who pays everybody is also the person who sells the work.

### A different tool prints the slip

If what you need is a **per-weaver payment slip on a thermal roll**, with yarn norms and loom days, built for a phone at the loom shed, that is a different tool and this one deliberately does not reimplement it:

<https://sreenivas-sadhu-prabhakara.github.io/handloom-piece-rate-wage-register/>

This one is the treasurer's side: many artisans, one balance each, and the payout file reconciled against the bank.

## The named rules it implements

| What the tool does | The instrument it rests on |
| --- | --- |
| Treats the register as a record that may be added to but not altered: corrections are new entries referencing the original, and no line may be back-dated behind a settled payment | The general requirement that a wage register be contemporaneous and its corrections traceable. **The specific form, retention period and inspection rules differ by state, by trade and by establishment** — this tool implements the principle, not any one state's form |
| Compares what an artisan earned per declared day against a daily minimum wage **you type in**, and prints the source you typed beside it | India: the **Code on Wages, 2019**, in force since 21 November 2025, covers every job, not only a list of trades. Each state still fixes its own rates by notification, by skill and area ([source](https://www.aaptaxlaw.com/labour-codes/minimum-wage-floor-wage-code-on-wages.html), checked 22 December 2026). Philippines: fixed by the **Regional Tripartite Wages and Productivity Board** for each region under the **Wage Rationalization Act (Republic Act No. 6727)**, with the Labor Code providing for the regulation of payment by results — *pakyaw*, task, piece or commission basis |
| Holds a withholding label, rate and thresholds that are **entirely yours**, applies them to the work credited in a window, and never posts a deduction by itself | India: payments to contractors, **Income-tax Act, 2025, section 393(1), Table Sl. No. 6(i)** ([source](https://www.aubsp.com/income-tax-act-2025-section-393)) for a credit or payment from 1 April 2026, **section 194C of the 1961 Act** before that ([switch date](https://www.incometax.gov.in/iec/foportal/help/all-topics/e-filing-services/tds-compliance)). A single payment above one limit, or a tax year above the other, is enough, and passing the year limit brings in the year's earlier payments ([worked example](https://taxguru.in/income-tax/section-194c-tds-payment-contractor.html)). Companies, firms and societies must deduct; an individual or HUF only if last year's turnover was above ₹1 crore (business) or ₹50 lakh (profession) ([source](https://taxgst.in/tds-on-contractors-section-194c-rate-threshold/)). All checked 22 December 2026. **The rate and both limits are yours to type** |
| Says beside the entry form that an Indian employee may lose at most half of a period's wages to deductions; does not enforce it | **Code on Wages, 2019, s.18**, since 21 November 2025: all deductions together, advances recovered included, at most 50% of the wages of the period; the rest carries forward ([source](https://www.taxmann.com/post/blog/wages-central-rules-2026-code-on-wages-chapter-wise-guide/), checked 22 December 2026) |
| Matches payments against a payout file on the reference, and describes the shape of a reference without claiming to verify it | **UPI** transfers, run by the **National Payments Corporation of India**, carry a twelve-digit retrieval reference number that apps and statements label UTR or RRN; a **NEFT** or **RTGS** credit carries a sixteen-character UTR whose first four characters are the sending bank's IFSC prefix. **InstaPay**, **PESONet** and **GCash** number their transfers differently between institutions, so the tool asserts nothing about their shape and accepts any reference |
| Keeps every amount as a whole number of the smallest coin | Not a rule from outside: a wage is a legally significant figure and a binary float cannot hold ₹45.50 exactly |

**Every rate in this tool is yours and is labelled "check the current notification".** There is no minimum-wage table here, no withholding rate and no threshold — and that is the point. An Indian minimum wage is fixed per state, by skill and area, and revised with dearness allowance; a Philippine one is fixed per region by its own wage board. A number baked into a binary would be wrong somewhere on the day it shipped.

## Install and run

One binary, nothing outside the Go standard library. With Go 1.25 or later:

```sh
# build it once, then run the binary anywhere
go build -o artisan-payment-wage-ledger .
./artisan-payment-wage-ledger

# or run it straight from the source directory
go run .

# choose a different port or data file
./artisan-payment-wage-ledger -addr 127.0.0.1:8137 -data ~/collective-register.json
```

Then open <http://127.0.0.1:8080/>.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | Address to listen on. Loopback only, so the tool is not reachable from your network. |
| `-data` | `./artisan-payment-wage-ledger-data.json` | Path to the local data file. |

Run the tests with `go test ./...`.

**Start here:** put your artisans on the panel under *Panel &amp; settings* — a short code you already use, a name, and the UPI address or GCash number you pay them at. Set the collective's name and currency. Then write lines under *Write a line*, and when a payout run is done, export the debits from your bank as CSV and load them under *Reconcile a payout file*.

### The payout file

Any CSV with a date column and an amount column. The reader looks for the columns rather than demanding a layout, so an export with a preamble above the header, the columns in any order and the amount in a `Debit` column all work:

| It looks for | In a header containing |
| --- | --- |
| the reference | `utr`, `rrn`, `reference`, `ref no`, `transaction id`, `upi ref` |
| the date | `date` |
| the amount | `debit`, `withdrawal`, `amount`, `paid out` |
| who was paid | `beneficiary`, `payee`, `narration`, `particulars`, `remarks`, `details`, `upi id`, `vpa`, `mobile` |
| an artisan code, if the file has one | `artisan`, `weaver`, `maker`, `member code` |

Dates are read as written: `2026-03-25`, `25/03/2026`, `25-Mar-2026`, with or without a time on the end. **An ambiguous date like `03/04/2026` is always read day-first**, as an Indian or Philippine export means it. A row that cannot be read produces a warning naming the line of the file, and the rest still imports.

**The payout file is never stored.** It is read, reconciled and forgotten when the tool stops. What the register keeps is what you confirmed by putting a reference on a payment line.

## Where your data is stored, and who can read it

In the single JSON file named by `-data`, holding your panel, every line of the register and your settings. The path is printed when the tool starts and shown in the interface. Back it up by copying that one file. It is written atomically — to a temporary file in the same directory, then renamed into place — so an interrupted write cannot corrupt what you already had.

**Who can read the file:**

- the operating-system account that runs the tool — the file is written with mode `0600`, owner read and write only;
- an administrator or `root` on that machine, who can read any file on it;
- anyone who copies the file, restores it from a backup, syncs the folder to a cloud drive, or takes the disk. **It is not encrypted.**

It holds artisans' names, villages, phone numbers, payment handles and what each of them was paid. That is a decision about where it lives, not a detail. If the laptop is shared, give the treasurer their own account on it.

**No government identity number is asked for or stored** — no Aadhaar, no PAN, no PhilSys number, no e-Shram UAN. A wage register does not need one to do its arithmetic, and a JSON file on a laptop is the wrong place to keep one. The only identifier for an artisan is the short code you already use in your own book, plus the payment handle a payout goes to.

Nothing leaves your machine. The interface is embedded in the binary, the tool binds to the loopback address, and it makes **no outbound network call of any kind** — no account, no telemetry, no analytics, no update check, no third-party script or font, and no connection to any bank, wallet or payment system.

## Scope and accuracy

**What it does not do.**

- **It does not verify a payment reference.** It cannot. It makes no network call and is connected to no payment system. When it says a reference has "the shape of" a UPI RRN, that is an observation about twelve digits and nothing more. A reference that matches proves the two sides of *your own records* agree, not that money arrived.
- **It does not calculate anybody's minimum wage or tax.** It compares your figures against your figures. Every rate in it was typed in by its user and is labelled *check the current notification*.
- **It does not pay anyone.** It initiates no transfer, connects to no bank or wallet, and submits nothing anywhere. You make the payouts in your own app and write the references in here.
- **It does not know about anything you did not type in.** A lot you did not record cannot appear, a rate typed wrongly stays wrong, and a payment nobody wrote up is invisible until the payout file finds it.
- **It is not a payslip printer.** It produces a statement of account. For a numbered slip for a weaver, see the companion tool linked above.
- **It holds one currency per register**, rupees or pesos. A collective paying in both keeps two registers.

**Deliberate limits in the rules it does enforce.**

- *Advance recovery is not capped.* For an employee in India all deductions from one wage period, advances recovered included, may take at most 50% of that period's wages; the rest carries forward (Code on Wages, 2019, s.18, since 21 November 2025). The limit does not cover payments to contractors, and Philippine rules differ. This tool does not know who is an employee, so it says this beside the entry form and still lets you post a payment that recovers the whole advance.
- *What counts as one payment for withholding.* The work credited since the last payment on the account, or the work that one advance mostly covers. Tax on an advance may be due on the day it is paid; the tool counts it only when the work is credited. The tax year starts on 1 April in a rupee register and on 1 January in a peso one.
- *The withholding figure changed on 22 December 2026.* Earlier versions said nothing was due on a single payment above your limit until the year limit was passed too, did not go back to the year's earlier payments, and counted the year from the start of the account. No line in a register changes; only the figure the statement suggests does. The statement now shows the tax year's total beside what you deducted, so check it for the current year.
- *A saved label that names section 194C is not changed for you.* A note at the top says so, and one button takes the new name.
- *The write-up window is a convention*, not a rule from anywhere — a month by default, yours to change between one day and about six months. It exists so that a line cannot be slipped into a period that has already been reported.
- *Material returned unused* has no kind of its own. Reverse the material line with the reason and post the right one; the register then shows both, which is what a bound book would.
- *Reconciliation is session-scoped.* The payout file is deliberately not saved, so a match is not remembered across a restart. Confirm a match by putting the reference on the payment line — that is in the register for good.

**Confirm every rate, threshold and obligation** — the minimum wage for this trade in this state or region, whether you must withhold tax and at what rate, what register you are required to keep and for how long — with your state labour department, your regional wage board, or your own adviser, before relying on anything here. This is a book-keeping tool. It is not legal advice and it is not an accountant.

MIT licensed.
