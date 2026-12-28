package chart

import (
	"strings"
	"testing"
)

func (f *fixture) labCase(p int, sent, due, batch string) int {
	e, _ := f.add(Entry{Kind: KindLabCase, Patient: p, Teeth: []Tooth{46, 16}, WorkType: "Crown", Lab: "Smile Lab",
		Material: "Zirconia", Shade: "A2", Batch: batch, EventDate: sent, DueDate: due})
	return e.Seq
}

func (f *fixture) stage(c int, stage, on, due string) {
	f.add(Entry{Kind: KindLabEvent, Ref: c, Stage: stage, EventDate: on, DueDate: due, Reason: "r"})
}

func row(b Board, id int) BoardRow {
	for _, r := range b.Rows {
		if r.Case.ID == id {
			return r
		}
	}
	return BoardRow{}
}

// Hazard 5: a forgotten lab case, or a board that looks clear when it is not.
func TestLabBoardLevels(t *testing.T) {
	f := newFixture(t)
	p := f.patient("Meera")
	overdue := f.labCase(p, "2026-12-01", "2026-12-08", "")
	today := f.labCase(p, "2026-12-01", "2026-12-20", "")
	soon := f.labCase(p, "2026-12-01", "2026-12-22", "")
	later := f.labCase(p, "2026-12-01", "2026-12-23", "")
	tryin := f.labCase(p, "2026-12-01", "2026-12-05", "")
	f.stage(tryin, StageTryIn, "2026-12-06", "")
	stale := f.labCase(p, "2026-11-01", "2026-11-10", "")
	f.stage(stale, StageReceived, "2026-11-10", "")
	fitted := f.labCase(p, "2026-11-01", "2026-11-10", "")
	f.stage(fitted, StageReceived, "2026-11-10", "")
	f.stage(fitted, StageFitted, "2026-11-12", "")

	b := LabBoard(f.view(), "2026-12-20", 14)
	check := func(id int, level, text string) {
		t.Helper()
		r := row(b, id)
		if r.Level != level || !strings.Contains(r.Status, text) {
			t.Errorf("case %d: %s %q, want %s containing %q", id, r.Level, r.Status, level, text)
		}
	}
	check(overdue, LevelRed, "12 days late")
	check(today, LevelAmber, "Due back today")
	check(soon, LevelAmber, "in 2 days")
	check(later, LevelGreen, "in 3 days")
	check(tryin, LevelAmber, "14 days")
	check(stale, LevelRed, "longer than your 14 days")
	check(fitted, LevelGrey, "No batch recorded")
	if b.Rows[0].Level != LevelRed || b.Rows[len(b.Rows)-1].Open || b.Open != 6 || b.Total != 7 {
		t.Fatalf("order or counts wrong: first %s, open %d, total %d", b.Rows[0].Level, b.Open, b.Total)
	}
	// The same board judged a day later: the try-in case crosses the limit.
	if r := row(LabBoard(f.view(), "2026-12-21", 14), tryin); r.Level != LevelRed {
		t.Errorf("try-in at 15 days still %s", r.Level)
	}
}

func TestEmptyBoardSaysNothingRecorded(t *testing.T) {
	b := LabBoard(newFixture(t).view(), "2026-12-20", 0)
	if b.Total != 0 || b.Open != 0 || len(b.Rows) != 0 {
		t.Fatalf("%+v", b)
	}
}

func TestLabStagesInOrder(t *testing.T) {
	f := newFixture(t)
	p := f.patient("Meera")
	c := f.labCase(p, "2026-12-01", "2026-12-08", "")
	_, _, err := f.try(Entry{Kind: KindLabEvent, Ref: c, Stage: StageFitted, EventDate: "2026-12-09"})
	wantErr(t, err, "next it can only be")
	_, _, err = f.try(Entry{Kind: KindLabEvent, Ref: c, Stage: StageTryIn, EventDate: "2026-11-30"})
	wantErr(t, err, "cannot be earlier")
	f.stage(c, StageTryIn, "2026-12-08", "")
	_, _, err = f.try(Entry{Kind: KindLabEvent, Ref: c, Stage: StageReturned, EventDate: "2026-12-09"})
	wantErr(t, err, "promises it back")
	f.stage(c, StageReturned, "2026-12-09", "2026-12-16")
	r := row(LabBoard(f.view(), "2026-12-20", 14), c)
	if r.Level != LevelRed || r.Case.DueDate != "2026-12-16" {
		t.Fatalf("returned case should be judged by its new due date: %+v", r)
	}
	_, _, err = f.try(Entry{Kind: KindLabCase, Patient: p, WorkType: "Crown", Lab: "X", EventDate: "2026-12-10", DueDate: "2026-12-09"})
	wantErr(t, err, "before it was sent")
	_, _, err = f.try(Entry{Kind: KindLabCase, Patient: p, WorkType: "Crown", Lab: "X", EventDate: "2026-12-10"})
	wantErr(t, err, "promised it back")
	_, _, err = f.try(Entry{Kind: KindLabEvent, Ref: c, Stage: StageCancelled, EventDate: "2026-12-19"})
	wantErr(t, err, "say why")

	// Only the latest stage may be voided, and voiding it puts the case back.
	steps := f.view().Cases[c].Steps
	_, _, err = f.try(Entry{Kind: KindVoid, Ref: steps[0].Seq, Reason: "x"})
	wantErr(t, err, "later returned stage")
	f.add(Entry{Kind: KindVoid, Ref: steps[1].Seq, Reason: "lab did not take it back"})
	if got := f.view().Cases[c]; got.Stage != StageTryIn || got.DueDate != "2026-12-08" {
		t.Fatalf("after void: %s due %s", got.Stage, got.DueDate)
	}
}

// Hazard 6: a batch typed two ways, so a recall misses a patient.
func TestBatchSearch(t *testing.T) {
	f := newFixture(t)
	p := f.patient("Meera")
	q := f.patient("Joseph")
	a := f.labCase(p, "2026-12-01", "2026-12-08", "LOT-4471 b")
	f.labCase(q, "2026-12-01", "2026-12-08", "LOT4417B")
	f.labCase(q, "2026-12-01", "2026-12-08", "")
	c := f.labCase(q, "2026-12-01", "2026-12-08", "")
	f.add(Entry{Kind: KindLabEvent, Ref: c, Stage: StageReceived, EventDate: "2026-12-08", Batch: "lot 4471-B"})

	got, err := FindBatch(f.view(), "lot4471b")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Matches) != 2 || got.Matches[0].Label != CaseLabel(a) || got.Matches[1].Label != CaseLabel(c) {
		t.Fatalf("matches %+v", got.Matches)
	}
	if len(got.Lookalikes) != 1 || got.Lookalikes[0].Batch != "LOT4417B" {
		t.Fatalf("near miss not shown: %+v", got.Lookalikes)
	}
	if got.Unbatched != 1 || got.Searched != 4 {
		t.Fatalf("unbatched %d searched %d", got.Unbatched, got.Searched)
	}
	if _, err := FindBatch(f.view(), " - "); err == nil {
		t.Fatal("empty search accepted")
	}
}

func TestPatientCorrectionKeepsIdentity(t *testing.T) {
	f := newFixture(t)
	p := f.patient("Mera")
	f.plan(p, 16, "", "A", 100)
	f.add(Entry{Kind: KindPatient, Corrects: p, Name: "Meera", BirthYear: 1985, Reason: "spelling"})
	v := f.view()
	if v.Patients[p].Name != "Meera" || !v.Patients[p].Corrected || len(v.Patients) != 1 {
		t.Fatalf("%+v", v.Patients)
	}
	if v.Items[p+1].Patient != p {
		t.Fatal("item lost its patient")
	}
}
