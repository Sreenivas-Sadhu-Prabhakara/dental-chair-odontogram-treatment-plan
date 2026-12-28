package chart

import "testing"

// Review bug: after a case was sent back, "Correct details" saved a new due date
// and said so, but the board kept judging by the sent-back stage's date, so an
// overdue case read "in time". A changed due date there must be refused; an
// unchanged one (the form shows the current due date) must leave the board alone.
func TestCorrectingASentBackCaseCannotSilentlyKeepTheOldDueDate(t *testing.T) {
	f := newFixture(t)
	p := f.patient("Meera")
	c := f.labCase(p, "2026-12-01", "2026-12-08", "")
	f.stage(c, StageTryIn, "2026-12-08", "")
	f.stage(c, StageReturned, "2026-12-09", "2027-01-15")
	fix := Entry{Kind: KindLabCase, Corrects: c, Patient: p, Teeth: []Tooth{46, 16}, WorkType: "Crown", Lab: "Smile Lab",
		Material: "Zirconia", Shade: "A2", EventDate: "2026-12-01", DueDate: "2026-12-19", Reason: "lab said the 19th"}
	_, _, err := f.try(fix)
	wantErr(t, err, "sent back on 2026-12-09")

	// Correcting the shade with the due date as the form shows it is still allowed,
	// and the board keeps the sent-back due date.
	fix.DueDate, fix.Shade, fix.Reason = "2027-01-15", "A3", "shade typo"
	f.add(fix)
	v := f.view()
	if got := v.Cases[c]; got.Shade != "A3" || got.DueDate != "2027-01-15" {
		t.Fatalf("shade %s due %s, want A3 due 2027-01-15", got.Shade, got.DueDate)
	}

	// The way to fix the date: void the sent-back stage and record it again.
	steps := v.Cases[c].Steps
	f.add(Entry{Kind: KindVoid, Ref: steps[len(steps)-1].Seq, Reason: "wrong due date"})
	f.stage(c, StageReturned, "2026-12-09", "2026-12-19")
	if r := row(LabBoard(f.view(), "2026-12-20", 14), c); r.Level != LevelRed || r.Case.DueDate != "2026-12-19" {
		t.Fatalf("re-recorded sent-back stage: %s due %s", r.Level, r.Case.DueDate)
	}
}

// Review bug: a voided bill was printed from the items as they are now, so after
// the bill was voided and an item re-priced, its lines no longer added up to its
// total and misstated what had been charged.
func TestVoidedBillKeepsTheLinesAsBilled(t *testing.T) {
	f := newFixture(t)
	p := f.patient("Meera")
	a := f.plan(p, 16, "MO", "COMP", 180050)
	b := f.plan(p, 0, "", "SCALE", 120000)
	f.done(a, "2026-12-11")
	f.done(b, "2026-12-11")
	first, _ := f.add(Entry{Kind: KindBill, Patient: p, Lines: []int{a, b}, EventDate: "2026-12-12"})
	f.add(Entry{Kind: KindVoid, Ref: first.Seq, Reason: "fee agreed lower"})
	f.add(Entry{Kind: KindPlan, Corrects: a, Patient: p, Tooth: 16, Surfaces: "MO", Code: "COMP", Name: "COMP procedure",
		FeeMinor: 160000, Currency: INR, EventDate: "2026-12-10", Reason: "discount"})
	second, _ := f.add(Entry{Kind: KindBill, Patient: p, Lines: []int{a, b}, EventDate: "2026-12-13"})

	v := f.view()
	for _, tc := range []struct {
		seq       int
		comp, sum int64
	}{{first.Seq, 180050, 300050}, {second.Seq, 160000, 280000}} {
		d := BillDetail(v, v.Bills[tc.seq])
		var sum int64
		for _, l := range d.Lines {
			sum += l.FeeMinor
		}
		if d.Lines[0].FeeMinor != tc.comp || sum != tc.sum || d.Total != tc.sum {
			t.Fatalf("bill %d: composite %d, lines sum %d, total %d; want %d, %d, %d", d.No, d.Lines[0].FeeMinor, sum, d.Total, tc.comp, tc.sum, tc.sum)
		}
	}
}
