package chart

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// DueSoonDays is how close a due date is before the board shows it amber.
// It is this tool's own convention, not anyone's rule.
const DueSoonDays = 2

// DefaultWaitDays is how long a case may sit at the clinic (for try-in, or
// received and not fitted) before the board turns it red. The clinic sets its own.
const DefaultWaitDays = 14

// Board levels, worst first.
const (
	LevelRed   = "red"
	LevelAmber = "amber"
	LevelGreen = "green"
	LevelGrey  = "grey"
)

// BoardRow is one lab case as the board shows it.
type BoardRow struct {
	Case    LabCase  `json:"case"`
	Label   string   `json:"label"`
	Patient string   `json:"patient"`
	Teeth   string   `json:"teeth"`
	Stage   string   `json:"stage"`
	Level   string   `json:"level"`
	Status  string   `json:"status"`
	Days    int      `json:"days"`
	Open    bool     `json:"open"`
	Next    []string `json:"next"`
	NoBatch bool     `json:"noBatch"`
}

// Board is every lab case, open ones first and worst first.
type Board struct {
	Today  string         `json:"today"`
	Rows   []BoardRow     `json:"rows"`
	Counts map[string]int `json:"counts"`
	Open   int            `json:"open"`
	Total  int            `json:"total"`
}

// LabBoard judges every case against today. today is taken by the caller at
// the moment of asking, so a page left open overnight does not judge by yesterday.
func LabBoard(v *View, today string, waitDays int) Board {
	if waitDays <= 0 {
		waitDays = DefaultWaitDays
	}
	b := Board{Today: today, Rows: []BoardRow{}, Counts: map[string]int{LevelRed: 0, LevelAmber: 0, LevelGreen: 0, LevelGrey: 0}}
	for _, c := range v.Cases {
		if c.Voided {
			continue
		}
		row := BoardRow{Case: *c, Label: CaseLabel(c.ID), Teeth: TeethText(c.Teeth), Stage: stageText(c.Stage), Next: transitions[c.Stage]}
		if row.Next == nil {
			row.Next = []string{}
		}
		if p := v.Patients[c.Patient]; p != nil {
			row.Patient = p.Label + " " + p.Name
		}
		row.NoBatch = len(c.Batches()) == 0
		switch c.Stage {
		case stageAtLab:
			row.Open = true
			row.Days = DaysBetween(today, c.DueDate)
			switch {
			case row.Days < 0:
				row.Level, row.Status = LevelRed, fmt.Sprintf("Overdue: due back %s, %s late. Chase %s.", c.DueDate, plural(-row.Days, "day"), c.Lab)
			case row.Days == 0:
				row.Level, row.Status = LevelAmber, "Due back today from "+c.Lab+"."
			case row.Days <= DueSoonDays:
				row.Level, row.Status = LevelAmber, fmt.Sprintf("Due back %s, in %s.", c.DueDate, plural(row.Days, "day"))
			default:
				row.Level, row.Status = LevelGreen, fmt.Sprintf("At the lab, due back %s, in %s.", c.DueDate, plural(row.Days, "day"))
			}
		case StageTryIn, StageReceived:
			row.Open = true
			row.Days = DaysBetween(c.StageOn, today)
			what := "At the clinic for try-in"
			if c.Stage == StageReceived {
				what = "Received, not yet fitted"
			}
			row.Level, row.Status = LevelAmber, fmt.Sprintf("%s since %s (%s). Book the patient.", what, c.StageOn, plural(row.Days, "day"))
			if row.Days > waitDays {
				row.Level = LevelRed
				row.Status += fmt.Sprintf(" Waiting longer than your %s limit.", plural(waitDays, "day"))
			}
		case StageFitted:
			row.Level, row.Status = LevelGrey, "Fitted on "+c.StageOn+"."
			if row.NoBatch {
				row.Status += " No batch recorded: this case cannot be traced if a material is recalled."
			}
		case StageCancelled:
			row.Level, row.Status = LevelGrey, "Cancelled on "+c.StageOn+"."
		}
		b.Counts[row.Level]++
		b.Total++
		if row.Open {
			b.Open++
		}
		b.Rows = append(b.Rows, row)
	}
	rank := map[string]int{LevelRed: 0, LevelAmber: 1, LevelGreen: 2, LevelGrey: 3}
	slices.SortFunc(b.Rows, func(x, y BoardRow) int {
		if x.Open != y.Open {
			if x.Open {
				return -1
			}
			return 1
		}
		if rank[x.Level] != rank[y.Level] {
			return rank[x.Level] - rank[y.Level]
		}
		if x.Case.DueDate != y.Case.DueDate {
			return strings.Compare(x.Case.DueDate, y.Case.DueDate)
		}
		return x.Case.ID - y.Case.ID
	})
	return b
}

// TeethText lists FDI teeth with their Universal numbers.
func TeethText(teeth []Tooth) string {
	if len(teeth) == 0 {
		return "no tooth given"
	}
	parts := make([]string, len(teeth))
	for i, t := range teeth {
		parts[i] = strconv.Itoa(int(t)) + " (U" + t.Universal() + ")"
	}
	return strings.Join(parts, ", ")
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

// ---------- batch recall ----------

// BatchHit is a case whose recorded batch matches, or nearly matches, a search.
type BatchHit struct {
	Label   string `json:"label"`
	Patient string `json:"patient"`
	Batch   string `json:"batch"`
	Stage   string `json:"stage"`
	Detail  string `json:"detail"`
}

// BatchSearch is the answer to "which patients got this batch?".
type BatchSearch struct {
	Query      string     `json:"query"`
	Matches    []BatchHit `json:"matches"`
	Lookalikes []BatchHit `json:"lookalikes"`
	Unbatched  int        `json:"unbatched"`
	Searched   int        `json:"searched"`
}

// FindBatch matches batches with case, spaces and punctuation ignored, and
// lists near misses beside the result so a mistyped batch is not missed.
// It also counts cases with no batch at all, which no search can find.
func FindBatch(v *View, query string) (BatchSearch, error) {
	q := Key(query)
	if q == "" {
		return BatchSearch{}, fmt.Errorf("type a batch or lot number to search for")
	}
	out := BatchSearch{Query: query, Matches: []BatchHit{}, Lookalikes: []BatchHit{}}
	ids := make([]int, 0, len(v.Cases))
	for id, c := range v.Cases {
		if !c.Voided {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		c := v.Cases[id]
		out.Searched++
		batches := c.Batches()
		if len(batches) == 0 {
			out.Unbatched++
			continue
		}
		hit := BatchHit{Label: CaseLabel(c.ID), Stage: stageText(c.Stage),
			Detail: fmt.Sprintf("%s, %s, %s, teeth %s", c.WorkType, c.Material, c.Lab, TeethText(c.Teeth))}
		if p := v.Patients[c.Patient]; p != nil {
			hit.Patient = p.Label + " " + p.Name
		}
		matched, near := "", ""
		for _, batch := range batches {
			if Key(batch) == q {
				matched = batch
			} else if Lookalike(Key(batch), q) {
				near = batch
			}
		}
		if matched != "" {
			hit.Batch = matched
			out.Matches = append(out.Matches, hit)
		} else if near != "" {
			hit.Batch = near
			out.Lookalikes = append(out.Lookalikes, hit)
		}
	}
	return out, nil
}

// ---------- patient chart and plan ----------

// ToothState is what the chart shows on one tooth button.
type ToothState struct {
	Tooth     Tooth  `json:"tooth"`
	Universal string `json:"universal"`
	Name      string `json:"name"`
	Findings  int    `json:"findings"`
	Planned   int    `json:"planned"`
	Done      int    `json:"done"`
	Missing   bool   `json:"missing"`
	Latest    string `json:"latest"`
}

// HistoryLine is one thing that happened, for the tooth history and the plan.
type HistoryLine struct {
	Seq    int    `json:"seq"`
	Date   string `json:"date"`
	Tooth  Tooth  `json:"tooth"`
	Text   string `json:"text"`
	Struck bool   `json:"struck"`
	Mark   string `json:"mark"`
}

// PlanLine is an item on the treatment plan, with its fee written out.
type PlanLine struct {
	Item
	ToothLabel string `json:"toothLabel"`
	FeeText    string `json:"feeText"`
}

// BillView is a bill with its lines written out, ready to print.
type BillView struct {
	Bill
	Lines     []PlanLine `json:"items"`
	TotalText string     `json:"totalText"`
	Patient   Patient    `json:"patientInfo"`
}

// Summary is everything about one patient.
type Summary struct {
	Patient   Patient            `json:"patient"`
	Teeth     map[int]ToothState `json:"teeth"`
	History   []HistoryLine      `json:"history"`
	Plan      []PlanLine         `json:"plan"`
	Bills     []BillView         `json:"bills"`
	Cases     []BoardRow         `json:"cases"`
	Estimate  string             `json:"estimate"`
	DoneText  string             `json:"doneText"`
	Billed    string             `json:"billed"`
	Unbilled  string             `json:"unbilled"`
	ToDo      string             `json:"toDo"`
	Mixed     bool               `json:"mixedCurrency"`
	UnbilledN int                `json:"unbilledCount"`
}

// PatientSummary derives one patient's chart, plan, totals, bills and lab cases.
func PatientSummary(v *View, id int, today string, waitDays int) (Summary, error) {
	p := v.Patients[id]
	if p == nil {
		return Summary{}, fmt.Errorf("there is no patient %s", PatientLabel(id))
	}
	s := Summary{Patient: *p, Teeth: map[int]ToothState{}, History: []HistoryLine{}, Plan: []PlanLine{}, Bills: []BillView{}, Cases: []BoardRow{}}
	for _, rows := range [][][]Tooth{AllTeeth(false), AllTeeth(true)} {
		for _, row := range rows {
			for _, t := range row {
				s.Teeth[int(t)] = ToothState{Tooth: t, Universal: t.Universal(), Name: t.Name(), Missing: v.ToothMissing(id, t)}
			}
		}
	}

	estimate, done, billed, unbilled, todo := Totals{}, Totals{}, Totals{}, Totals{}, Totals{}
	latest := map[Tooth]string{}
	for _, f := range sortedFindings(v, id) {
		mark := ""
		if f.Corrected {
			mark = "corrected"
		}
		if f.Voided {
			mark = "voided"
		}
		text := Conditions[f.Condition]
		if f.Surfaces != "" {
			text += " on " + f.Surfaces
		}
		if f.Note != "" {
			text += ": " + f.Note
		}
		s.History = append(s.History, HistoryLine{Seq: f.ID, Date: f.ObservedOn, Tooth: f.Tooth, Text: "Finding: " + text, Struck: f.Voided, Mark: mark})
		if !f.Voided {
			ts := s.Teeth[int(f.Tooth)]
			ts.Findings++
			if f.ObservedOn >= latest[f.Tooth] {
				latest[f.Tooth] = f.ObservedOn
				ts.Latest = Conditions[f.Condition]
			}
			s.Teeth[int(f.Tooth)] = ts
		}
	}
	for _, it := range sortedItems(v) {
		if it.Patient != id {
			continue
		}
		line := PlanLine{Item: *it, ToothLabel: it.Tooth.Label(), FeeText: FormatMinor(it.Currency, it.FeeMinor)}
		s.Plan = append(s.Plan, line)
		mark := ""
		if it.Corrected {
			mark = "corrected"
		}
		if it.Voided {
			mark = "voided"
		}
		what := it.Code + " " + it.Name
		if it.Surfaces != "" {
			what += " (" + it.Surfaces + ")"
		}
		s.History = append(s.History, HistoryLine{Seq: it.ID, Date: it.PlannedOn, Tooth: it.Tooth, Text: "Planned: " + what + ", quoted " + line.FeeText, Struck: it.Voided, Mark: mark})
		if it.Voided {
			continue
		}
		switch it.Status {
		case StatusDone:
			s.History = append(s.History, HistoryLine{Seq: it.DoneSeq, Date: it.DoneOn, Tooth: it.Tooth, Text: "Done: " + what})
		case StatusCancelled:
			s.History = append(s.History, HistoryLine{Seq: it.CancelSeq, Date: it.CancelOn, Tooth: it.Tooth, Text: "Cancelled: " + what + " — " + it.Reason})
		}
		if it.Status == StatusCancelled {
			continue
		}
		estimate.Add(it.Currency, it.FeeMinor)
		ts := s.Teeth[int(it.Tooth)]
		switch it.Status {
		case StatusPlanned:
			todo.Add(it.Currency, it.FeeMinor)
			ts.Planned++
		case StatusDone:
			done.Add(it.Currency, it.FeeMinor)
			ts.Done++
			if it.BillSeq != 0 {
				billed.Add(it.Currency, it.FeeMinor)
			} else {
				unbilled.Add(it.Currency, it.FeeMinor)
				s.UnbilledN++
			}
		}
		if it.Tooth != 0 {
			s.Teeth[int(it.Tooth)] = ts
		}
	}
	slices.SortStableFunc(s.History, func(a, b HistoryLine) int {
		if a.Date != b.Date {
			return strings.Compare(a.Date, b.Date)
		}
		return a.Seq - b.Seq
	})
	s.Estimate, s.DoneText, s.Billed, s.Unbilled, s.ToDo = estimate.Text(), done.Text(), billed.Text(), unbilled.Text(), todo.Text()
	s.Mixed = len(estimate) > 1

	for _, b := range sortedBills(v) {
		if b.Patient == id {
			s.Bills = append(s.Bills, BillDetail(v, b))
		}
	}
	for _, row := range LabBoard(v, today, waitDays).Rows {
		if row.Case.Patient == id {
			s.Cases = append(s.Cases, row)
		}
	}
	return s, nil
}

// BillDetail writes a bill's lines out as they stood when it was issued, so a
// voided bill still shows what was charged. The total is the one hashed into
// the bill entry, not recomputed.
func BillDetail(v *View, b *Bill) BillView {
	out := BillView{Bill: *b, Lines: []PlanLine{}, TotalText: FormatMinor(b.Currency, b.Total)}
	if p := v.Patients[b.Patient]; p != nil {
		out.Patient = *p
	}
	for _, it := range b.items {
		out.Lines = append(out.Lines, PlanLine{Item: it, ToothLabel: it.Tooth.Label(), FeeText: FormatMinor(it.Currency, it.FeeMinor)})
	}
	return out
}

func sortedFindings(v *View, patient int) []*Finding {
	var out []*Finding
	for _, f := range v.Findings {
		if f.Patient == patient {
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b *Finding) int { return a.ID - b.ID })
	return out
}

func sortedBills(v *View) []*Bill {
	var out []*Bill
	for _, b := range v.Bills {
		out = append(out, b)
	}
	slices.SortFunc(out, func(a, b *Bill) int { return a.ID - b.ID })
	return out
}
