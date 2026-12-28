# Sewing-Line Bundle Ticket &amp; Operator Piece-Rate

Barcoded bundle tickets per cut lot and size; operators scan as each operation is completed;
piece-rate earnings per operator, live work in progress by operation and line, and a shift payout
sheet a worker can check against their own coupons.

One Go binary, no dependencies outside the standard library, a small web interface on the loopback
address, and one plain JSON file on your own machine. **No outbound network connection of any kind.**

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — open-source software
for micro and small businesses in India and the Philippines.
Explainer: <https://sreenivas-sadhu-prabhakara.github.io/sewing-line-bundle-ticket-operator-piece/>

---

## What it does

Cut parts move through sewing in bundles with a ticket tied to them. An operator does one operation
on the whole bundle and tears the coupon for it. At the end of the shift somebody counts coupons and
works out what everybody is owed. That count is slow, it goes wrong, and it is argued about — so this
tool is built around the argument rather than around the count.

**It prints the tickets.** Give it a cut lot, a style, the sizes and how many pieces go in a bundle,
and it issues the bundles — remainders included, never rounded away — and draws a printable ticket
for each one: the bundle's identity, a Code 128 barcode of the ticket code, the code in readable
characters under it, and one tear-off coupon per operation with the rate printed on it.

**It records the scans, and pays each coupon once.** A bundle and operation pays one operator once.
Scan the same coupon twice and the second scan answers *"already recorded as entry #N, 24 pieces at
37.5 paise, ₹9.00 — it has not been paid twice"*. Scan a coupon another operator holds and you are
told who holds it, when, and that a supervisor corrects their entry if the ticket really was yours.
Both refused scans are **recorded**, not dropped, so a noisy line leaves a trace and a dispute has
evidence.

**It snapshots the rate onto the scan.** The rate sheet is configuration and you can revise it. The
revision changes what the *next* scan pays and it cannot reach back: every entry carries the rate it
was recorded at and the date that rate took effect, and the payout sheet shows the snapshot.

**It never edits and never deletes.** A miscount is put right by appending a correction that
references the entry it supersedes, with a reason. The original stays. Earnings are worked out by
replaying the register every time they are asked for, so there is no stored total that can drift away
from the entries it is supposed to summarise. A correction keeps the superseded entry's rate, so
correcting a count six weeks later still pays the rate that was in force on the day.

**It treats a sequence gap as a signal.** A bundle scanned at operation 40 while operation 30 was
never recorded is either a skipped step or a missed scan — a garment that will come back from
finishing, or an operator who did the work and will not be paid for it. The tool flags it with the
bundle and the gap, cites the operation bill it breaches, and refuses to guess which it was. The
missed-scan reconciliation lists every such bundle, worst first (bundles that have already left the
line come first, because nobody can go back and look at those), with what the gap would be worth.

**It keeps "not recorded" apart from "not done".** Three states, everywhere, in different words:

| state | what it means |
|---|---|
| recorded | a scan stands. Somebody did it and somebody is being paid for it. |
| declared not done | somebody signed a declaration, with a reason, that the operation was not performed. The only thing in this tool that means no work was done. |
| **not recorded** | **nothing is known.** The work may have been done by somebody whose scan was missed. Never shown as nought, never counted as "not done", never left out of a total that would then read as complete. |

The same applies to people. An operator with no scans is **"not recorded"**, not "earned nothing" —
on a payout sheet those are opposite claims and only one of them is safe to pay.

**It produces a payout sheet an operator can check.** Every row: the bundle, the size, the operation
and its sequence, the pieces, the rate applied, **the date that rate took effect**, the rate-sheet
reference, and the amount. Refused and superseded rows are on the sheet too, at nought, with the
reason — a coupon that was torn and not paid is the thing a worker most needs to see. The sheet
checks its own arithmetic before it says it balances, and says *do not pay this sheet* when it does
not.

## Who it's for

Garment sewing units in **India** and the **Philippines** that pay operators by the piece through the
bundle and coupon system — the units where the person doing the shift-end coupon count is also the
supervisor, and where "my coupons say 14 bundles and the sheet says 11" is a weekly conversation.

Useful for a single line of a dozen operators and for a floor of several lines; everything filters by
line, cut lot and style.

## The rules it implements

This tool implements **no statute**. There is no statutory register here, no prescribed form and no
official export. The rules below are **this tool's own rules**, chosen so the register can be
defended, and each one is enforced in code and proved by a test.

| rule | what it means | where |
|---|---|---|
| One coupon, one payment | A bundle and operation pays one operator once. Later scans are recorded and not paid. | `internal/bundles/ledger.go` · `Scan`, `Holder` |
| The loser is told | A refused scan names the entry that holds the coupon, the operator who holds it and the time, in the answer and in the register. | `ledger.go` · `Scan` |
| The rate is snapshotted | Every paying entry carries its own rate, effective date and rate-sheet reference. Revising a bill cannot change past earnings. | `money.go` · `Rate`; `ledger.go` · `Entry` |
| Append only | No edit path, no delete path, no back-dating. A correction is a new entry superseding the old one, with a reason. | `ledger.go` · `Correct` |
| Totals are derived | Earnings and work in progress are a replay of the entries. Nothing is stored. The replay depends on the supersession relation, never on the order entries sit in. | `ledger.go` · `Live` |
| The clock is the clock | The recording time is read from this machine when the entry is appended and can never be supplied by a caller. The shift date is asserted by a person and is a separate, labelled field. A gap of more than a day between them is shown. | `server.go` · `decodeBody`; `ledger.go` · `checkShiftDate` |
| A gap is reported, not guessed | An operation missing below the furthest one recorded is flagged with the bundle, the gap and the bill it breaches. The tool never decides whether it was a skipped step or a missed scan. | `sequence.go` · `BundleFlags`, `Reconcile` |
| Unknown is not nought | Not recorded, declared not done and recorded are three separate states in the model, the WIP view, the payout sheet and the CSV. | `views.go` · `OperationState` |
| Money is integers | Amounts in minor units (paise / centavos) as `int64`. Rates in thousandths of a minor unit per piece, so 37.5 paise a piece is exact. **Rounding: half up, at each payout line**, to the nearest minor unit; the sheet total is the sum of the already-rounded lines and never a rounding of a bigger sum. | `money.go` · `Rate.Amount`, `RoundingRule` |
| The sheet checks itself | The total is compared against the sum of the lines and against the sum of the operator sub-totals before the sheet reports that it reconciles. | `views.go` · `Payout` |
| Damage is loud | A correction pointing at a missing entry, a forked correction chain, an entry against a missing bundle or a paying entry with no rate are reported on every sheet, which is stamped *do not pay*. | `ledger.go` · `Verify` |

### What the law says, and what this tool does not do about it

Paying by the piece is regulated, and **this tool checks none of it**. It is a register and a
calculator, not a compliance check, and it does not make anybody compliant. Named here so you know
what is still yours to do, and **confirm the current position for yourself** — commencement,
notifications and wage orders change:

- **India** — minimum rates of wages, for time work and for piece work, are notified by your
  **State** under the **Code on Wages, 2019**, in force since **21 November 2025** for all
  employments; it repealed the **Minimum Wages Act, 1948**, which still governs work done before that
  date. No State rate may be below the central floor wage. The Code on Wages (Central) Rules,
  notified 8 May 2026, bind only central-sphere workplaces; most small units follow their State's
  rules, and where a State has not made new ones its old rules continue so far as they do not
  conflict with the Code. Source: [PRS India, Code on Wages (Central) Rules, 2026](https://prsindia.org/billtrack/code-on-wages-central-rules-2026),
  position as checked on 22 December 2026. Whether a piece-rated operator's earnings reach the
  applicable minimum for the period worked is **not** computed here.
- **Philippines** — the **Labor Code of the Philippines (Presidential Decree No. 442)**, Article 101,
  *Payment by results*, provides for the regulation of payment by results including piece rates.
  Regional wage orders and the applicable piece rates are **not** in this tool.

No rate in this tool is a legal rate. Every rate is one you typed in, off your own rate sheet, with
the date it took effect and a reference you can show.

## Install and run

Go 1.25 or newer. Nothing else.

```sh
git clone https://github.com/Sreenivas-Sadhu-Prabhakara/sewing-line-bundle-ticket-operator-piece.git
cd sewing-line-bundle-ticket-operator-piece
go build -o sewing-line-bundle-ticket-operator-piece .
./sewing-line-bundle-ticket-operator-piece
```

Then open <http://127.0.0.1:20615>. Flags:

```
-addr 127.0.0.1:20615                                      address to listen on (loopback by default)
-data ./sewing-line-bundle-ticket-operator-piece-data.json  the one local data file
```

Checks:

```sh
gofmt -l .      # no output
go vet ./...
go test ./...
```

A first look: open the interface, go to **Setup & data** and load the worked example. Every figure
in it is made up for the demonstration and the rates are **not** a recommendation.

### Who can read your data

Everything is in the one file `-data` points at. It holds **operator names, their scans and their
earnings** — personal data about people's work and pay.

- It is written with permissions `0600`: readable and writable by **the user account that runs the
  tool, and by nobody else on that machine**, plus anyone with administrator or root access to it,
  and anyone who can read your backups.
- It is never sent anywhere. The tool makes no outbound connection, has no telemetry and no update
  check, and the interface loads nothing from any other origin.
- The tool listens on `127.0.0.1` by default, so nothing on your network can reach it. If you change
  `-addr` to a LAN address to put a scanning station on another machine, **anyone who can reach that
  address can read and write the whole register** — there is no login. Do that only on a network you
  control.
- Exported filenames carry a shift date and never a person: `payout-2026-12-01.csv`. The sheet inside
  names operators, because that is what a payout sheet is for; where you put the file is a decision.
- Copy the file and the copy is readable by whoever can read the copy. Back it up the way you back up
  anything else that matters.

## Scope and accuracy — what it does NOT do

- **It is not a payroll system.** No attendance, no overtime, no minimum-wage top-up, no statutory
  deductions, no PF or SSS, no payslip. It works out what the coupons come to and stops there.
- **It checks no law.** See above. It cannot tell you whether a rate is lawful or whether an
  operator's earnings reach a minimum wage.
- **It is not a statutory register** and produces no prescribed form. The CSV exports are this tool's
  own layout, for your own use.
- **It does not claim to be tamper-evident.** There is no hash chain. The register is append-only
  *through this tool*; anybody who can write to the data file can change it with a text editor. What
  the tool does is re-read the file on every sheet and report the damage it can detect — a correction
  pointing at an entry that is no longer there, a forked correction chain, an entry against a bundle
  that does not exist, a paying entry with no rate — and refuse to call such a sheet payable. That is
  detection of likely damage, not proof of integrity.
- **It does not sync between machines.** One machine, one file. Two scanning stations on two
  computers would be two separate registers; this tool cannot merge them. If you need more than one
  station, point them at one machine with `-addr` and accept the warning above.
- **The barcode encoder has not been verified against published reference data, and no scanner
  compatibility is claimed.** It implements Code 128 Code Set B with the modulo-103 check character
  and ten-module quiet zones, written out from the symbology's own structure. What *is* proved
  (`internal/bundles/code128_test.go`): the symbol table satisfies every structural rule of Code 128
  that holds independently of the table — six elements and eleven modules per data character, seven
  and thirteen for the stop, every element one to four modules, an even number of bar modules in
  every character, no two characters sharing a pattern — and an independent decoder reads every
  symbol the encoder produces back to the exact string it went in as, refusing a symbol whose check
  character disagrees with its data. **Print one ticket and pass it over your own reader before you
  print five hundred.**
- **It does not read barcodes.** A handheld scanner in keyboard-wedge mode types the ticket code into
  the box, which is how these readers normally work. There is no camera scanning.
- **It cannot tell a skipped step from a missed scan**, and does not try. It reports the gap and
  leaves the decision to a person, because the two are opposite claims about whether somebody worked.
- **It knows only what is scanned.** An operation nobody scanned is unknown, not undone. A bundle
  nobody has touched has no sequence to be out of, and so raises no flag — an empty flag list is
  never a statement that all the work is in.
- **The worked example is fiction.** The style, the operations and every rate in it are invented for
  the demonstration.

## Licence

MIT. See [LICENSE](LICENSE).
