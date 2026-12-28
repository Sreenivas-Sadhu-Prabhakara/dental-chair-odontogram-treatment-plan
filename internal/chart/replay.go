package chart

import (
	"fmt"
	"slices"
	"strings"
)

// Patient is a registered patient. ID is the sequence number of the entry that
// registered them, and stays the same when their details are corrected.
type Patient struct {
	ID        int    `json:"id"`
	Label     string `json:"label"`
	Name      string `json:"name"`
	BirthYear int    `json:"birthYear,omitempty"`
	Phone     string `json:"phone,omitempty"`
	FileNo    string `json:"fileNo,omitempty"`
	Corrected bool   `json:"corrected"`
	Voided    bool   `json:"voided"`
}

// Finding is something recorded on a tooth.
type Finding struct {
	ID         int    `json:"id"`
	Patient    int    `json:"patient"`
	Tooth      Tooth  `json:"tooth"`
	Surfaces   string `json:"surfaces"`
	Condition  string `json:"condition"`
	ObservedOn string `json:"observedOn"`
	Note       string `json:"note"`
	Corrected  bool   `json:"corrected"`
	Voided     bool   `json:"voided"`
}

// Item statuses.
const (
	StatusPlanned   = "planned"
	StatusDone      = "done"
	StatusCancelled = "cancelled"
)

// Item is one planned procedure and what has happened to it since.
type Item struct {
	ID        int      `json:"id"`
	Patient   int      `json:"patient"`
	Tooth     Tooth    `json:"tooth"`
	Surfaces  string   `json:"surfaces"`
	Code      string   `json:"code"`
	Name      string   `json:"name"`
	FeeMinor  int64    `json:"feeMinor"`
	Currency  Currency `json:"currency"`
	PlannedOn string   `json:"plannedOn"`
	Note      string   `json:"note"`
	Status    string   `json:"status"`
	DoneOn    string   `json:"doneOn,omitempty"`
	DoneSeq   int      `json:"doneSeq,omitempty"`
	CancelOn  string   `json:"cancelledOn,omitempty"`
	CancelSeq int      `json:"cancelSeq,omitempty"`
	Reason    string   `json:"reason,omitempty"`
	BillSeq   int      `json:"billSeq,omitempty"`
	BillNo    int      `json:"billNo,omitempty"`
	Corrected bool     `json:"corrected"`
	Voided    bool     `json:"voided"`
}

// Bill is completed procedures billed together. Its total is the snapshot
// written into the hashed entry when it was issued.
type Bill struct {
	ID       int      `json:"id"`
	No       int      `json:"no"`
	Patient  int      `json:"patient"`
	IssuedOn string   `json:"issuedOn"`
	Lines    []int    `json:"lines"`
	Total    int64    `json:"totalMinor"`
	Currency Currency `json:"currency"`
	Voided   bool     `json:"voided"`
	Reason   string   `json:"voidReason,omitempty"`
	items    []Item   // the lines as they stood when the bill was issued
}

// Fee is the clinic's current price for a procedure code.
type Fee struct {
	ID       int      `json:"id"`
	Code     string   `json:"code"`
	Name     string   `json:"name"`
	FeeMinor int64    `json:"feeMinor"`
	Currency Currency `json:"currency"`
	SetOn    string   `json:"setOn"`
}

// LabStep is one recorded stage of a lab case.
type LabStep struct {
	Seq     int    `json:"seq"`
	Stage   string `json:"stage"`
	Date    string `json:"date"`
	DueDate string `json:"dueDate,omitempty"`
	Batch   string `json:"batch,omitempty"`
	Note    string `json:"note,omitempty"`
	Voided  bool   `json:"voided"`
}

// LabCase is work sent to a dental lab, and where it is now.
type LabCase struct {
	ID        int       `json:"id"`
	Patient   int       `json:"patient"`
	Teeth     []Tooth   `json:"teeth"`
	WorkType  string    `json:"workType"`
	Lab       string    `json:"lab"`
	Material  string    `json:"material"`
	Shade     string    `json:"shade"`
	Batch     string    `json:"batch"`
	SentOn    string    `json:"sentOn"`
	Note      string    `json:"note"`
	Stage     string    `json:"stage"`
	StageOn   string    `json:"stageOn"`
	DueDate   string    `json:"dueDate"`
	Steps     []LabStep `json:"steps"`
	Corrected bool      `json:"corrected"`
	Voided    bool      `json:"voided"`
}

// Batches are every batch recorded for the case, at sending and at receipt.
func (c *LabCase) Batches() []string {
	out := []string{}
	if strings.TrimSpace(c.Batch) != "" {
		out = append(out, c.Batch)
	}
	for _, s := range c.Steps {
		if !s.Voided && strings.TrimSpace(s.Batch) != "" {
			out = append(out, s.Batch)
		}
	}
	return out
}

// View is the clinic's record as the log says it is now.
type View struct {
	Patients  map[int]*Patient
	Findings  map[int]*Finding
	Items     map[int]*Item
	Bills     map[int]*Bill
	Fees      map[string]*Fee // by Key(code)
	Cases     map[int]*LabCase
	Voided    map[int]int   // entry seq → the void entry that cancelled it
	Corrected map[int][]int // root seq → corrections, oldest first
	Anomalies []string      // things in the file the tool could not make sense of
	bills     int
}

// transitions are the lab stages allowed after each stage.
var transitions = map[string][]string{
	stageAtLab:    {StageTryIn, StageReceived, StageCancelled},
	StageTryIn:    {StageReturned, StageReceived, StageCancelled},
	StageReceived: {StageFitted, StageReturned, StageCancelled},
}

// Replay derives the view from the entries, in order. A correction replaces the
// content of the entry it corrects, keeping its identity, so a correction
// recorded late gives the same result as the right entry recorded on time.
func Replay(entries []Entry) *View {
	v := &View{
		Patients: map[int]*Patient{}, Findings: map[int]*Finding{}, Items: map[int]*Item{},
		Bills: map[int]*Bill{}, Fees: map[string]*Fee{}, Cases: map[int]*LabCase{},
		Voided: map[int]int{}, Corrected: map[int][]int{},
	}
	bySeq := map[int]Entry{}
	effective := map[int]Entry{}
	for _, e := range entries {
		bySeq[e.Seq] = e
		switch {
		case e.Kind == KindVoid:
			v.Voided[e.Ref] = e.Seq
		case e.Corrects != 0:
			root, ok := bySeq[e.Corrects]
			if !ok || root.Kind != e.Kind || root.Corrects != 0 {
				v.anomaly(e.Seq, "corrects entry %d, which is not an earlier entry of the same kind", e.Corrects)
				continue
			}
			v.Corrected[e.Corrects] = append(v.Corrected[e.Corrects], e.Seq)
			e.Seq = root.Seq
			effective[root.Seq] = e
		default:
			effective[e.Seq] = e
		}
	}

	asOf := map[int]Entry{}    // a plan item's content as the walk reaches each entry
	doneOn := map[int]string{} // the done date as the walk reaches each entry
	for _, raw := range entries {
		if raw.Kind == KindPlan && raw.Corrects != 0 && bySeq[raw.Corrects].Kind == KindPlan {
			asOf[raw.Corrects] = raw
		}
		if raw.Kind == KindVoid || raw.Corrects != 0 {
			continue
		}
		e := effective[raw.Seq]
		voided := v.Voided[e.Seq] != 0
		corrected := len(v.Corrected[e.Seq]) > 0
		switch e.Kind {
		case KindPatient:
			v.Patients[e.Seq] = &Patient{ID: e.Seq, Label: PatientLabel(e.Seq), Name: e.Name, BirthYear: e.BirthYear,
				Phone: e.Phone, FileNo: e.FileNo, Corrected: corrected, Voided: voided}
		case KindFinding:
			v.Findings[e.Seq] = &Finding{ID: e.Seq, Patient: e.Patient, Tooth: e.Tooth, Surfaces: e.Surfaces,
				Condition: e.Condition, ObservedOn: e.EventDate, Note: e.Note, Corrected: corrected, Voided: voided}
		case KindPlan:
			asOf[e.Seq] = raw
			v.Items[e.Seq] = &Item{ID: e.Seq, Patient: e.Patient, Tooth: e.Tooth, Surfaces: e.Surfaces, Code: e.Code,
				Name: e.Name, FeeMinor: e.FeeMinor, Currency: e.Currency, PlannedOn: e.EventDate, Note: e.Note,
				Status: StatusPlanned, Corrected: corrected, Voided: voided}
		case KindDone, KindCancel:
			if e.Kind == KindDone {
				doneOn[e.Ref] = e.EventDate
			}
			if voided {
				continue
			}
			it := v.Items[e.Ref]
			if it == nil || it.Status != StatusPlanned {
				v.anomaly(e.Seq, "marks item %d %s, but it is not a planned item", e.Ref, e.Kind)
				continue
			}
			if e.Kind == KindDone {
				it.Status, it.DoneOn, it.DoneSeq = StatusDone, e.EventDate, e.Seq
			} else {
				it.Status, it.CancelOn, it.CancelSeq, it.Reason = StatusCancelled, e.EventDate, e.Seq, e.Reason
			}
		case KindBill:
			v.bills++
			b := &Bill{ID: e.Seq, No: v.bills, Patient: e.Patient, IssuedOn: e.EventDate, Lines: e.Lines,
				Total: e.Total, Currency: e.Currency, Voided: voided}
			if voided {
				b.Reason = bySeq[v.Voided[e.Seq]].Reason
			}
			for _, line := range e.Lines {
				if it, p := v.Items[line], asOf[line]; it != nil {
					snap := *it
					snap.Tooth, snap.Surfaces, snap.Code, snap.Name, snap.FeeMinor, snap.Currency, snap.Note = p.Tooth, p.Surfaces, p.Code, p.Name, p.FeeMinor, p.Currency, p.Note
					snap.DoneOn = doneOn[line]
					b.items = append(b.items, snap)
				}
			}
			v.Bills[e.Seq] = b
			if voided {
				continue
			}
			for _, line := range e.Lines {
				it := v.Items[line]
				if it == nil || it.Status != StatusDone || it.BillSeq != 0 {
					v.anomaly(e.Seq, "bills item %d, which is not a completed, unbilled item", line)
					continue
				}
				it.BillSeq, it.BillNo = e.Seq, b.No
			}
		case KindFee:
			if voided {
				continue
			}
			v.Fees[Key(e.Code)] = &Fee{ID: e.Seq, Code: e.Code, Name: e.Name, FeeMinor: e.FeeMinor,
				Currency: e.Currency, SetOn: DateOf(raw.RecordedAt)}
		case KindLabCase:
			v.Cases[e.Seq] = &LabCase{ID: e.Seq, Patient: e.Patient, Teeth: e.Teeth, WorkType: e.WorkType, Lab: e.Lab,
				Material: e.Material, Shade: e.Shade, Batch: e.Batch, SentOn: e.EventDate, Note: e.Note,
				Stage: stageAtLab, StageOn: e.EventDate, DueDate: e.DueDate, Steps: []LabStep{},
				Corrected: corrected, Voided: voided}
		case KindLabEvent:
			c := v.Cases[e.Ref]
			if c == nil {
				v.anomaly(e.Seq, "is a stage of lab case %d, which does not exist", e.Ref)
				continue
			}
			step := LabStep{Seq: e.Seq, Stage: e.Stage, Date: e.EventDate, DueDate: e.DueDate, Batch: e.Batch, Note: e.Note, Voided: voided}
			c.Steps = append(c.Steps, step)
			if voided {
				continue
			}
			if !slices.Contains(transitions[c.Stage], e.Stage) {
				v.anomaly(e.Seq, "moves lab case %d from %s to %s, which is not an allowed step", e.Ref, c.Stage, e.Stage)
				continue
			}
			c.Stage, c.StageOn = e.Stage, e.EventDate
			if e.Stage == StageReturned {
				c.Stage, c.DueDate = stageAtLab, e.DueDate
			}
		default:
			v.anomaly(e.Seq, "has a kind this tool does not know (%q)", e.Kind)
		}
	}
	return v
}

func (v *View) anomaly(seq int, format string, args ...any) {
	v.Anomalies = append(v.Anomalies, fmt.Sprintf("entry %d ", seq)+fmt.Sprintf(format, args...))
}

// PatientLabel is how a patient is shown everywhere: P- and their entry number.
func PatientLabel(id int) string { return fmt.Sprintf("P-%d", id) }

// CaseLabel is how a lab case is shown: L- and its entry number.
func CaseLabel(id int) string { return fmt.Sprintf("L-%d", id) }

// activePatient returns a registered, not-voided patient.
func (v *View) activePatient(id int) (*Patient, error) {
	p := v.Patients[id]
	if p == nil || p.Voided {
		return nil, fmt.Errorf("patient %s is not on the register", PatientLabel(id))
	}
	return p, nil
}

// ToothMissing reports whether the latest active finding on a tooth records it missing.
func (v *View) ToothMissing(patient int, t Tooth) bool {
	latest := (*Finding)(nil)
	for _, f := range v.Findings {
		if f.Voided || f.Patient != patient || f.Tooth != t {
			continue
		}
		if latest == nil || f.ObservedOn > latest.ObservedOn || (f.ObservedOn == latest.ObservedOn && f.ID > latest.ID) {
			latest = f
		}
	}
	if latest != nil && latest.Condition == "missing" {
		return true
	}
	// An extraction recorded as done also leaves the tooth missing.
	for _, it := range v.Items {
		if !it.Voided && it.Patient == patient && it.Tooth == t && it.Status == StatusDone && isExtraction(it) &&
			(latest == nil || it.DoneOn >= latest.ObservedOn) {
			return true
		}
	}
	return false
}

// isExtraction is a heuristic on the clinic's own procedure names.
// shortcut: matches "extract" in the name or code only; upgrade to a flag on the price list if clinics name it otherwise.
func isExtraction(it *Item) bool {
	return strings.Contains(Key(it.Name), "extract") || strings.Contains(Key(it.Code), "extract")
}
