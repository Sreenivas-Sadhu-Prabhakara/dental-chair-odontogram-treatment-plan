package chart

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// fixture is a log with a clock that moves one minute per entry.
type fixture struct {
	t   *testing.T
	log *Log
	now time.Time
}

func newFixture(t *testing.T) *fixture {
	return &fixture{t: t, log: &Log{}, now: time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)}
}

func (f *fixture) add(e Entry) (Entry, []string) {
	f.t.Helper()
	got, warnings, err := f.try(e)
	if err != nil {
		f.t.Fatalf("%s: %v", e.Kind, err)
	}
	return got, warnings
}

func (f *fixture) try(e Entry) (Entry, []string, error) {
	f.now = f.now.Add(time.Minute)
	return f.log.Append(e, f.now, false)
}

func (f *fixture) view() *View { return Replay(f.log.Entries) }

func (f *fixture) patient(name string) int {
	e, _ := f.add(Entry{Kind: KindPatient, Name: name, BirthYear: 1985})
	return e.Seq
}

func (f *fixture) plan(p int, tooth Tooth, surfaces, code string, fee int64) int {
	e, _ := f.add(Entry{Kind: KindPlan, Patient: p, Tooth: tooth, Surfaces: surfaces, Code: code, Name: code + " procedure",
		FeeMinor: fee, Currency: INR, EventDate: "2026-12-10"})
	return e.Seq
}

func (f *fixture) done(item int, on string) {
	f.add(Entry{Kind: KindDone, Ref: item, EventDate: on})
}

func wantErr(t *testing.T, err error, contains string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), contains) {
		t.Fatalf("got %v, want an error containing %q", err, contains)
	}
}

// Hazard 1 (patient half): a second registration of the same person.
func TestLookalikePatientNeedsConfirmation(t *testing.T) {
	f := newFixture(t)
	f.add(Entry{Kind: KindPatient, Name: "Asha Rao", Phone: "98450 12345"})
	_, _, err := f.try(Entry{Kind: KindPatient, Name: "asha  rao."})
	var look *LookalikeError
	if !errors.As(err, &look) || len(look.Similar) != 1 {
		t.Fatalf("same name typed differently not caught: %v", err)
	}
	_, _, err = f.try(Entry{Kind: KindPatient, Name: "Ravi Kumar", Phone: "+91 98450-12345"})
	if !errors.As(err, &look) {
		t.Fatalf("same phone not caught: %v", err)
	}
	f.now = f.now.Add(time.Minute)
	if _, _, err := f.log.Append(Entry{Kind: KindPatient, Name: "Asha Rao"}, f.now, true); err != nil {
		t.Fatalf("confirmed different person refused: %v", err)
	}
}

func TestOutOfRangeAndFutureDatesRefused(t *testing.T) {
	f := newFixture(t)
	p := f.patient("Meera")
	_, _, err := f.try(Entry{Kind: KindFinding, Patient: p, Tooth: 16, Condition: "caries", EventDate: "2026-12-25"})
	wantErr(t, err, "after today")
	_, _, err = f.try(Entry{Kind: KindFinding, Patient: p, Tooth: 19, Condition: "caries", EventDate: "2026-12-20"})
	wantErr(t, err, "not a tooth")
	_, _, err = f.try(Entry{Kind: KindFinding, Patient: p, Tooth: 11, Surfaces: "O", Condition: "caries", EventDate: "2026-12-20"})
	wantErr(t, err, "no occlusal")
	_, _, err = f.try(Entry{Kind: KindFinding, Patient: p, Tooth: 11, Condition: "decay?", EventDate: "2026-12-20"})
	wantErr(t, err, "not one of the conditions")
}

func TestMissingToothWarns(t *testing.T) {
	f := newFixture(t)
	p := f.patient("Meera")
	f.add(Entry{Kind: KindFinding, Patient: p, Tooth: 36, Condition: "missing", EventDate: "2026-12-01"})
	_, warnings := f.add(Entry{Kind: KindPlan, Patient: p, Tooth: 36, Surfaces: "MO", Code: "COMP", Name: "Composite", FeeMinor: 150000, Currency: INR, EventDate: "2026-12-10"})
	if len(warnings) == 0 || !strings.Contains(warnings[0], "missing") {
		t.Fatalf("filling on a missing tooth not warned: %v", warnings)
	}
	// An extraction recorded as done leaves the tooth missing too.
	ext, _ := f.add(Entry{Kind: KindPlan, Patient: p, Tooth: 46, Code: "EXT", Name: "Simple extraction", FeeMinor: 80000, Currency: INR, EventDate: "2026-12-10"})
	f.done(ext.Seq, "2026-12-15")
	if !f.view().ToothMissing(p, 46) {
		t.Fatal("extracted tooth not shown missing")
	}
}

// Hazard 3: money. The quote is a snapshot; a price change names what it leaves behind.
func TestPriceChangeDoesNotRequoteAndNamesLeftovers(t *testing.T) {
	f := newFixture(t)
	p := f.patient("Meera")
	f.add(Entry{Kind: KindFee, Code: "rct", Name: "Root canal", FeeMinor: 500000, Currency: INR})
	item := f.plan(p, 16, "", "RCT", 500000)
	_, warnings := f.add(Entry{Kind: KindFee, Code: "R C T", Name: "Root canal", FeeMinor: 600000, Currency: INR})
	joined := strings.Join(warnings, "\n")
	if !strings.Contains(joined, "same code as RCT") || !strings.Contains(joined, "₹5,000.00") {
		t.Fatalf("price change did not name the item still at the old fee: %v", warnings)
	}
	s, _ := PatientSummary(f.view(), p, "2026-12-20", 14)
	if s.Estimate != "₹5,000.00" {
		t.Fatalf("estimate re-priced to %s", s.Estimate)
	}
	f.done(item, "2026-12-18")
	b, _ := f.add(Entry{Kind: KindBill, Patient: p, Lines: []int{item}, EventDate: "2026-12-19"})
	if b.Total != 500000 || b.Currency != INR {
		t.Fatalf("bill total %d %s, want the quoted 500000 INR", b.Total, b.Currency)
	}
}

func TestBillingRules(t *testing.T) {
	f := newFixture(t)
	p := f.patient("Meera")
	q := f.patient("Joseph")
	a := f.plan(p, 16, "MOD", "COMP", 150050)
	b := f.plan(p, 0, "", "SCALE", 99999)
	c := f.plan(p, 11, "MI", "COMP", 120000)
	other := f.plan(q, 21, "", "COMP", 120000)
	f.done(a, "2026-12-11")
	f.done(b, "2026-12-11")

	_, _, err := f.try(Entry{Kind: KindBill, Patient: p, Lines: []int{a, c}, EventDate: "2026-12-12"})
	wantErr(t, err, "not done")
	_, _, err = f.try(Entry{Kind: KindBill, Patient: p, Lines: []int{a, a}, EventDate: "2026-12-12"})
	wantErr(t, err, "listed twice")
	_, _, err = f.try(Entry{Kind: KindBill, Patient: p, Lines: []int{other}, EventDate: "2026-12-12"})
	wantErr(t, err, "not a procedure of this patient")
	_, _, err = f.try(Entry{Kind: KindBill, Patient: p, Lines: []int{a}, EventDate: "2026-12-10"})
	wantErr(t, err, "after this bill's date")

	bill, _ := f.add(Entry{Kind: KindBill, Patient: p, Lines: []int{a, b}, EventDate: "2026-12-12", Total: 1})
	if bill.Total != 250049 {
		t.Fatalf("bill total %d, want 150050+99999 = 250049 (the caller's total is ignored)", bill.Total)
	}
	_, _, err = f.try(Entry{Kind: KindBill, Patient: p, Lines: []int{b}, EventDate: "2026-12-12"})
	wantErr(t, err, "already on bill 1")

	// A billed item cannot be corrected or un-done until its bill is voided.
	_, _, err = f.try(Entry{Kind: KindPlan, Corrects: a, Patient: p, Tooth: 16, Code: "COMP", Name: "x", FeeMinor: 1, Currency: INR, EventDate: "2026-12-10", Reason: "typo"})
	wantErr(t, err, "on bill 1")
	doneSeq := f.view().Items[a].DoneSeq
	_, _, err = f.try(Entry{Kind: KindVoid, Ref: doneSeq, Reason: "wrong"})
	wantErr(t, err, "bill 1")

	f.add(Entry{Kind: KindVoid, Ref: bill.Seq, Reason: "issued to wrong patient"})
	again, _ := f.add(Entry{Kind: KindBill, Patient: p, Lines: []int{a}, EventDate: "2026-12-13"})
	v := f.view()
	if v.Bills[again.Seq].No != 2 || !v.Bills[bill.Seq].Voided {
		t.Fatalf("bill numbers: voided bill keeps no. 1, reissue is no. 2; got %d", v.Bills[again.Seq].No)
	}
	s, _ := PatientSummary(v, p, "2026-12-20", 14)
	if s.Billed != "₹1,500.50" || s.Unbilled != "₹999.99" || s.ToDo != "₹1,200.00" || s.Estimate != "₹3,700.49" || s.UnbilledN != 1 {
		t.Fatalf("totals: billed %s unbilled %s to do %s estimate %s (%d unbilled)", s.Billed, s.Unbilled, s.ToDo, s.Estimate, s.UnbilledN)
	}
}

func TestCurrenciesNeverAdded(t *testing.T) {
	f := newFixture(t)
	p := f.patient("Joseph")
	a := f.plan(p, 16, "", "A", 10000)
	pb, _ := f.add(Entry{Kind: KindPlan, Patient: p, Tooth: 26, Code: "B", Name: "b", FeeMinor: 20000, Currency: PHP, EventDate: "2026-12-10"})
	f.done(a, "2026-12-11")
	f.done(pb.Seq, "2026-12-11")
	_, _, err := f.try(Entry{Kind: KindBill, Patient: p, Lines: []int{a, pb.Seq}, EventDate: "2026-12-12"})
	wantErr(t, err, "cannot go on one bill")
	s, _ := PatientSummary(f.view(), p, "2026-12-20", 14)
	if !s.Mixed || s.Estimate != "₹100.00 + ₱200.00" {
		t.Fatalf("mixed estimate %q", s.Estimate)
	}
}

func TestDoneAndCancelRules(t *testing.T) {
	f := newFixture(t)
	p := f.patient("Meera")
	a := f.plan(p, 16, "", "A", 100)
	_, _, err := f.try(Entry{Kind: KindDone, Ref: a, EventDate: "2026-12-09"})
	wantErr(t, err, "was planned on 2026-12-10")
	_, _, err = f.try(Entry{Kind: KindCancel, Ref: a, EventDate: "2026-12-11"})
	wantErr(t, err, "say why")
	f.add(Entry{Kind: KindCancel, Ref: a, EventDate: "2026-12-11", Reason: "patient chose extraction"})
	_, _, err = f.try(Entry{Kind: KindDone, Ref: a, EventDate: "2026-12-12"})
	wantErr(t, err, "already cancelled")
	s, _ := PatientSummary(f.view(), p, "2026-12-20", 14)
	if s.Estimate != "nothing" {
		t.Fatalf("cancelled item counted in estimate: %s", s.Estimate)
	}
}

// Hazard 4: history. Corrections keep identity and are visible; voids are
// refused while anything depends on the entry; a late correction gives the same totals.
func TestLateCorrectionGivesSameTotals(t *testing.T) {
	right := newFixture(t)
	p := right.patient("Meera")
	right.plan(p, 16, "MOD", "COMP", 180000)
	right.plan(p, 0, "", "SCALE", 90000)

	late := newFixture(t)
	q := late.patient("Meera")
	wrong := late.plan(q, 17, "MO", "COMP", 150000)
	late.plan(q, 0, "", "SCALE", 90000)
	late.add(Entry{Kind: KindPlan, Corrects: wrong, Patient: q, Tooth: 16, Surfaces: "dom", Code: "comp", Name: "COMP procedure",
		FeeMinor: 180000, Currency: INR, EventDate: "2026-12-10", Reason: "wrong tooth and fee"})

	a, _ := PatientSummary(right.view(), p, "2026-12-20", 14)
	b, _ := PatientSummary(late.view(), q, "2026-12-20", 14)
	if a.Estimate != b.Estimate || a.Estimate != "₹2,700.00" {
		t.Fatalf("estimates differ: on time %s, corrected late %s", a.Estimate, b.Estimate)
	}
	if b.Teeth[16].Planned != 1 || b.Teeth[17].Planned != 0 {
		t.Fatalf("correction did not move the item: 16=%d 17=%d", b.Teeth[16].Planned, b.Teeth[17].Planned)
	}
	it := late.view().Items[wrong]
	if !it.Corrected || it.ID != wrong || it.Surfaces != "MOD" || it.Code != "COMP" {
		t.Fatalf("corrected item %+v", it)
	}
}

func TestVoidRules(t *testing.T) {
	f := newFixture(t)
	p := f.patient("Meera")
	a := f.plan(p, 16, "", "A", 100)
	_, _, err := f.try(Entry{Kind: KindVoid, Ref: p, Reason: "duplicate"})
	wantErr(t, err, "still depend on it")
	_, _, err = f.try(Entry{Kind: KindVoid, Ref: a})
	wantErr(t, err, "say why")
	v, _ := f.add(Entry{Kind: KindVoid, Ref: a, Reason: "entered twice"})
	_, _, err = f.try(Entry{Kind: KindVoid, Ref: a, Reason: "again"})
	wantErr(t, err, "already voided")
	_, _, err = f.try(Entry{Kind: KindVoid, Ref: v.Seq, Reason: "undo"})
	wantErr(t, err, "cannot be voided")
	s, _ := PatientSummary(f.view(), p, "2026-12-20", 14)
	if s.Estimate != "nothing" || len(s.History) != 1 || !s.History[0].Struck {
		t.Fatalf("voided item should stay in history struck through and out of totals: %+v", s.History)
	}
	f.add(Entry{Kind: KindVoid, Ref: p, Reason: "test patient"})
	_, _, err = f.try(Entry{Kind: KindFinding, Patient: p, Tooth: 16, Condition: "caries", EventDate: "2026-12-20"})
	wantErr(t, err, "not on the register")
}

func TestChainVerifyNamesTheBrokenEntry(t *testing.T) {
	f := newFixture(t)
	p := f.patient("Meera")
	f.plan(p, 16, "", "A", 100000)
	f.plan(p, 26, "", "B", 200000)
	if v := f.log.Verify(); !v.OK || v.Entries != 3 {
		t.Fatalf("fresh chain: %+v", v)
	}
	raw, _ := json.Marshal(f.log)
	tampered := strings.Replace(string(raw), `"feeMinor":200000`, `"feeMinor":20000`, 1)
	var back Log
	if err := json.Unmarshal([]byte(tampered), &back); err != nil {
		t.Fatal(err)
	}
	v := back.Verify()
	if v.OK || v.BreakAtSeq != 3 || v.BreakAtIndex != 2 || !strings.Contains(v.Reason, "altered") {
		t.Fatalf("tampered fee not caught at entry 3: %+v", v)
	}
	// Removing an entry from the middle breaks the link of the one after it.
	cut := Log{Entries: append([]Entry{f.log.Entries[0]}, f.log.Entries[2:]...)}
	if v := cut.Verify(); v.OK || v.BreakAtIndex != 1 {
		t.Fatalf("removed entry not caught: %+v", v)
	}
}

func TestClockGoingBackwardsRefused(t *testing.T) {
	f := newFixture(t)
	f.patient("Meera")
	_, _, err := f.log.Append(Entry{Kind: KindPatient, Name: "Joseph"}, f.now.Add(-time.Hour), false)
	if !errors.Is(err, ErrClockWentBackwards) {
		t.Fatalf("back-dated recording accepted: %v", err)
	}
	if len(f.log.Entries) != 1 {
		t.Fatal("refused entry was written")
	}
}

func TestCanonicalFormIsVersioned(t *testing.T) {
	e := Entry{Seq: 1, Kind: KindPatient, Name: "x", PrevHash: GenesisHash}
	if !strings.HasPrefix(string(e.canonical()), "dco-entry-v1\n") {
		t.Fatal("canonical form has no version tag")
	}
	// Moving characters between fields must change the hash.
	a := Entry{Kind: KindPatient, Name: "ab", Phone: "c"}
	b := Entry{Kind: KindPatient, Name: "a", Phone: "bc"}
	if a.ComputeHash() == b.ComputeHash() {
		t.Fatal("field boundary not part of the hash")
	}
}
