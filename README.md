# Dental Chair: Odontogram, Treatment Plan & Lab-Case Tracker

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/): free, open-source tools for micro and small businesses in India and the Philippines. Catalog entry MSME-700.

## What it does

- **Clickable odontogram.** Permanent (11–48) and primary (51–85) teeth, drawn as you face the patient. Each tooth shows its FDI number, its Universal number and marks for findings, planned and done procedures, and whether it is recorded missing.
- **Tooth-by-tooth history.** Findings (caries, existing restoration or crown, root canal treated, missing, fracture, implant, mobility, other) and procedures, by surface, in date order.
- **Itemised treatment plan and estimate.** Each procedure is planned on a tooth (or for the whole mouth) with a quoted fee, prefilled from the clinic's own price list. Totals for the estimate, work still to do, done, done and not billed, and billed are all derived from the record.
- **Billing per completed procedure.** A bill takes only procedures marked done, each at most once, in one currency. Its total is worked out by the tool and written into the bill entry. Bills print as a statement of charges.
- **Dental-lab case board.** Impression sent (with the due date the lab promised), back at the clinic for try-in, sent back with a new due date, finished work received, fitted, or cancelled. Lab, material, shade and batch are kept on every case. Overdue cases are red, and so is work that has waited at the clinic longer than the clinic's own limit.
- **Batch recall.** Finds every case recorded with a batch or lot, ignoring case, spaces and punctuation. Near misses are listed beside the answer, and cases with no batch at all are counted.
- **Append-only, hash-chained record.** Nothing is edited or deleted. A correction is a new entry that supersedes the original and is marked as a correction. A void cancels an entry, strikes it through and keeps it. Each entry stores a SHA-256 hash of its own content and of the entry before it, and the chain check names the first entry that was altered, removed, reordered or back-dated.

## Who it's for

Single- and multi-chair dental clinics in India and the Philippines that keep the chart, the quote and the lab book on paper.

## The named rules it implements

| Rule | What the tool does with it | Source | Checked |
|---|---|---|---|
| FDI two-digit tooth notation, **ISO 3950:2016** (Dentistry — Designation system for teeth and areas of the oral cavity), confirmed by ISO in 2022 | The only tooth form stored. 11–18, 21–28, 31–38, 41–48 permanent, 51–55 … 81–85 primary. Anything else is refused. | https://www.iso.org/standard/68292.html | 2026-12-28 |
| **Universal Numbering System** (ADA): 1–32 permanent from the upper right third molar, A–T primary from the upper right second molar. Anterior teeth 6–11 / 22–27, primary C–H / M–R | Derived from FDI and shown beside it everywhere (chart, history, bills). It is never typed in. Pinned by tests. | https://ada.org/publications/cdt/glossary-of-dental-clinical-terms ; https://terminology.hl7.org/en/CodeSystem-ADAUniversalToothDesignationSystem.html | 2026-12-28 |
| Surface letters M, O, I, D, B, L | **This tool's own convention**, not taken from ISO 3950. The one rule enforced is anatomical: an incisor or canine has an incisal edge and no occlusal surface, a premolar or molar the reverse. | — | — |
| Lab board thresholds: amber within 2 days of due, red after 14 days waiting at the clinic | **This tool's own convention.** The waiting limit is a clinic setting. | — | — |

The tool cites no tax, invoicing or records-retention law, and applies none. A bill here is **not** a GST tax invoice and **not** a BIR-registered invoice or official receipt. It computes no tax. The interface, the printed bill and the docs page all say so.

## Install and run

```sh
go build
./dental-chair-odontogram-treatment-plan -addr 127.0.0.1:8080 -data ./clinic-data.json
```

Then open http://127.0.0.1:8080. It needs Go 1.25 or newer and the standard library only. Tests: `gofmt -l . && go vet ./... && go test ./...`.

The whole record is the one JSON file given to `-data`. It holds patients' names, years of birth, phone numbers and dental records. The tool writes it with mode 0600, so it is readable only by the operating-system user who runs the tool, and by anyone with administrator access to that machine or a copy of the file (such as a backup). Nothing is logged except the data file's path. The tool makes no outbound network connection. An empty, cut-off or foreign file is refused at start-up rather than opened as an empty record.

## Scope and accuracy: what it does not do

- No tax, no payments received, no discounts, no insurance or PhilHealth claims, no appointments, no X-rays or images, no consent forms, no prescriptions.
- It draws no clinical conclusion. The one cross-check it makes: planning work on, or recording a finding on, a tooth recorded missing (or with a done procedure whose name or code contains "extract") gives a warning, not a refusal.
- Fees are the clinic's own; it ships with none. A fee is copied into each plan item when the item is planned, so a later price change never re-quotes it. Setting a new price lists the unbilled items still quoted at a different fee.
- Money is in whole paise or centavos (`int64`). There is no division anywhere, so no rounding happens. INR and PHP are never added together.
- The record is on one machine. It does not sync between computers.
- The board knows only the cases entered. An empty board says "no lab cases are recorded", never "nothing overdue".
- The hash chain catches changes inside the file. It cannot catch entries cut off the end. For that, write down the head hash shown under Record & settings and compare it later. A broken chain is reported loudly on every page, but the tool still opens and still records.
- "Today" is the computer's local date at the moment of each entry and each board view.

Related Open MSME tools, not rebuilt here: ABHA-Linked Solo Clinic EMR (MSME-255), Clinic Token & Queue Board (MSME-257), PhilHealth Konsulta Claim Helper (MSME-260), Bio-Medical Waste Manifest Tracker (MSME-258).

MIT licensed.
