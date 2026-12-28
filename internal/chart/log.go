package chart

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Log is the clinic's whole record: entries, oldest first. Entries are only
// ever appended. Nothing in this package edits or removes one.
type Log struct {
	Entries []Entry `json:"entries"`
}

// LookalikeError refuses a patient whose name or phone looks like a patient
// already registered, until the user confirms they are a different person.
type LookalikeError struct {
	Similar []Patient
}

func (e *LookalikeError) Error() string {
	names := make([]string, len(e.Similar))
	for i, p := range e.Similar {
		names[i] = p.Label + " " + p.Name
	}
	return "this looks like a patient already registered (" + strings.Join(names, "; ") + "). Open that patient instead, or confirm this is a different person"
}

// ErrClockWentBackwards refuses an entry stamped before the one above it.
var ErrClockWentBackwards = errors.New("the computer's clock is earlier than the last entry's recording time")

const maxText = 500

// Append validates a draft against the record as it stands, seals it into the
// chain and returns it with any warnings the user must see. confirm says the
// user has seen a look-alike patient warning and this is a different person.
func (l *Log) Append(draft Entry, now time.Time, confirm bool) (Entry, []string, error) {
	v := Replay(l.Entries)
	warnings, err := l.validate(v, &draft, DateOf(now), confirm)
	if err != nil {
		return Entry{}, nil, err
	}
	sealed, err := l.seal(draft, now)
	return sealed, warnings, err
}

func (l *Log) seal(e Entry, now time.Time) (Entry, error) {
	now = now.UTC().Truncate(time.Second)
	e.PrevHash = GenesisHash
	if n := len(l.Entries); n > 0 {
		last := l.Entries[n-1]
		if now.Before(last.RecordedAt) {
			return Entry{}, fmt.Errorf("%w (%s, the last entry says %s). Nothing was recorded: put the clock right first, because an entry stamped earlier than the one above it cannot be told from a back-dated one",
				ErrClockWentBackwards, now.Format(time.RFC3339), last.RecordedAt.Format(time.RFC3339))
		}
		e.PrevHash = last.Hash
	}
	e.Seq = len(l.Entries) + 1
	e.RecordedAt = now
	e.Hash = e.ComputeHash()
	l.Entries = append(l.Entries, e)
	return e, nil
}

func (l *Log) bySeq(seq int) (Entry, bool) {
	if seq < 1 || seq > len(l.Entries) {
		return Entry{}, false
	}
	return l.Entries[seq-1], true
}

var correctable = []Kind{KindPatient, KindFinding, KindPlan, KindLabCase}

func clean(s string) string { return strings.Join(strings.Fields(s), " ") }

// validate checks a draft and fills in what the tool, not the user, decides
// (a bill's total, a normalised code). It never changes the log.
func (l *Log) validate(v *View, e *Entry, today string, confirm bool) ([]string, error) {
	var warnings []string
	e.Seq, e.RecordedAt, e.PrevHash, e.Hash = 0, time.Time{}, "", ""
	for _, s := range []*string{&e.Name, &e.Phone, &e.FileNo, &e.Code, &e.Lab, &e.WorkType, &e.Material, &e.Shade, &e.Batch, &e.Note, &e.Reason, &e.Condition, &e.Stage} {
		*s = clean(*s)
		if len(*s) > maxText {
			return nil, fmt.Errorf("a field is longer than %d characters", maxText)
		}
	}

	needDate := e.Kind != KindPatient && e.Kind != KindFee && e.Kind != KindVoid
	if needDate {
		d, err := ParseDate(e.EventDate)
		if err != nil {
			return nil, fmt.Errorf("the date it happened: %w", err)
		}
		if d > today {
			return nil, fmt.Errorf("the date it happened, %s, is after today (%s): record things once they have happened", d, today)
		}
		e.EventDate = d
	} else {
		e.EventDate = ""
	}

	// A correction must point at a live entry of the same kind that may be corrected.
	if e.Corrects != 0 {
		o, ok := l.bySeq(e.Corrects)
		switch {
		case !ok || o.Kind != e.Kind || o.Corrects != 0:
			return nil, fmt.Errorf("entry %d is not an original %s entry, so this cannot correct it", e.Corrects, e.Kind)
		case !slices.Contains(correctable, e.Kind):
			return nil, fmt.Errorf("a %s entry is not corrected in place: void it and record it again", e.Kind)
		case v.Voided[o.Seq] != 0:
			return nil, fmt.Errorf("entry %d has been voided and cannot be corrected", o.Seq)
		case e.Reason == "":
			return nil, errors.New("say why the entry is being corrected")
		case e.Kind != KindPatient && e.Patient != o.Patient:
			return nil, errors.New("a correction cannot move an entry to another patient: void it and record it under the right patient")
		}
	}

	switch e.Kind {
	case KindPatient:
		if e.Name == "" {
			return nil, errors.New("the patient's name is needed")
		}
		if e.BirthYear != 0 && (e.BirthYear < 1900 || e.BirthYear > time.Now().Year()) {
			return nil, fmt.Errorf("%d is not a year of birth", e.BirthYear)
		}
		e.Patient, e.Ref = 0, 0
		if !confirm {
			var similar []Patient
			for _, p := range v.Patients {
				if p.Voided || p.ID == e.Corrects {
					continue
				}
				sameName := Key(p.Name) == Key(e.Name) || Lookalike(Key(p.Name), Key(e.Name))
				samePhone := samePhone(p.Phone, e.Phone)
				if sameName || samePhone {
					similar = append(similar, *p)
				}
			}
			if len(similar) > 0 {
				slices.SortFunc(similar, func(a, b Patient) int { return a.ID - b.ID })
				return nil, &LookalikeError{Similar: similar}
			}
		}

	case KindFinding:
		if _, err := v.activePatient(e.Patient); err != nil {
			return nil, err
		}
		if e.Tooth == 0 {
			return nil, errors.New("pick the tooth the finding is on")
		}
		if err := checkTooth(e); err != nil {
			return nil, err
		}
		if _, ok := Conditions[e.Condition]; !ok {
			return nil, fmt.Errorf("%q is not one of the conditions this tool records", e.Condition)
		}
		if e.Condition == "other" && e.Note == "" {
			return nil, errors.New("say what was found in the note")
		}
		if e.Condition != "missing" && e.Condition != "implant" && v.ToothMissing(e.Patient, e.Tooth) {
			warnings = append(warnings, fmt.Sprintf("Tooth %s is recorded as missing. Check the tooth number before relying on this finding.", e.Tooth.Label()))
		}

	case KindPlan:
		if _, err := v.activePatient(e.Patient); err != nil {
			return nil, err
		}
		if err := checkTooth(e); err != nil {
			return nil, err
		}
		if e.Code == "" || e.Name == "" {
			return nil, errors.New("a planned procedure needs a code and a name")
		}
		e.Code = strings.ToUpper(e.Code)
		if err := checkFee(e); err != nil {
			return nil, err
		}
		if e.Corrects != 0 {
			it := v.Items[e.Corrects]
			if it.BillSeq != 0 {
				return nil, fmt.Errorf("item %d is on bill %d: void that bill first, then correct the item", it.ID, it.BillNo)
			}
		}
		if e.Tooth != 0 && v.ToothMissing(e.Patient, e.Tooth) {
			warnings = append(warnings, fmt.Sprintf("Tooth %s is recorded as missing. Check the tooth number.", e.Tooth.Label()))
		}
		if f := v.Fees[Key(e.Code)]; f != nil && (f.FeeMinor != e.FeeMinor || f.Currency != e.Currency) {
			warnings = append(warnings, fmt.Sprintf("Quoted %s for %s; the price list says %s. The quote is what will be billed.",
				FormatMinor(e.Currency, e.FeeMinor), e.Code, FormatMinor(f.Currency, f.FeeMinor)))
		}

	case KindDone, KindCancel:
		it := v.Items[e.Ref]
		if it == nil || it.Voided {
			return nil, fmt.Errorf("item %d is not a planned procedure", e.Ref)
		}
		if it.Status != StatusPlanned {
			return nil, fmt.Errorf("item %d is already %s", it.ID, it.Status)
		}
		if e.EventDate < it.PlannedOn {
			return nil, fmt.Errorf("item %d was planned on %s, so it cannot be %s on %s", it.ID, it.PlannedOn, e.Kind, e.EventDate)
		}
		if e.Kind == KindCancel && e.Reason == "" {
			return nil, errors.New("say why the procedure will not be done")
		}
		e.Patient = it.Patient

	case KindBill:
		if _, err := v.activePatient(e.Patient); err != nil {
			return nil, err
		}
		if len(e.Lines) == 0 {
			return nil, errors.New("pick at least one completed procedure to bill")
		}
		seen := map[int]bool{}
		var currency Currency
		var total int64
		for _, id := range e.Lines {
			it := v.Items[id]
			switch {
			case seen[id]:
				return nil, fmt.Errorf("item %d is listed twice", id)
			case it == nil || it.Voided || it.Patient != e.Patient:
				return nil, fmt.Errorf("item %d is not a procedure of this patient", id)
			case it.Status != StatusDone:
				return nil, fmt.Errorf("item %d (%s) is %s, not done: only completed procedures are billed", id, it.Name, it.Status)
			case it.BillSeq != 0:
				return nil, fmt.Errorf("item %d (%s) is already on bill %d", id, it.Name, it.BillNo)
			case currency != "" && it.Currency != currency:
				return nil, fmt.Errorf("items in %s and %s cannot go on one bill", currency, it.Currency)
			case e.EventDate < it.DoneOn:
				return nil, fmt.Errorf("item %d was done on %s, after this bill's date %s", id, it.DoneOn, e.EventDate)
			}
			seen[id], currency = true, it.Currency
			total += it.FeeMinor
		}
		e.Total, e.Currency, e.Ref = total, currency, 0

	case KindFee:
		if e.Code == "" || e.Name == "" {
			return nil, errors.New("a price needs a procedure code and a name")
		}
		e.Code = strings.ToUpper(e.Code)
		if err := checkFee(e); err != nil {
			return nil, err
		}
		if f := v.Fees[Key(e.Code)]; f != nil && f.Code != e.Code {
			warnings = append(warnings, fmt.Sprintf("%s is treated as the same code as %s.", e.Code, f.Code))
		}
		e.Patient = 0
		for _, it := range sortedItems(v) {
			if !it.Voided && it.BillSeq == 0 && it.Status != StatusCancelled && Key(it.Code) == Key(e.Code) &&
				(it.FeeMinor != e.FeeMinor || it.Currency != e.Currency) {
				warnings = append(warnings, fmt.Sprintf("Item %d for %s (%s, %s) is still quoted at %s and will be billed at that unless you correct it.",
					it.ID, PatientLabel(it.Patient), it.Name, it.Status, FormatMinor(it.Currency, it.FeeMinor)))
			}
		}

	case KindLabCase:
		if _, err := v.activePatient(e.Patient); err != nil {
			return nil, err
		}
		seen := map[Tooth]bool{}
		for _, t := range e.Teeth {
			if _, err := ParseTooth(int(t)); err != nil || t == 0 {
				return nil, fmt.Errorf("lab case teeth: %d is not a tooth", int(t))
			}
			if seen[t] {
				return nil, fmt.Errorf("tooth %d is listed twice", int(t))
			}
			seen[t] = true
		}
		slices.Sort(e.Teeth)
		if e.WorkType == "" || e.Lab == "" {
			return nil, errors.New("a lab case needs the type of work and the lab it went to")
		}
		due, err := ParseDate(e.DueDate)
		if err != nil {
			return nil, fmt.Errorf("the date the lab promised it back: %w", err)
		}
		if due < e.EventDate {
			return nil, fmt.Errorf("due back %s is before it was sent on %s", due, e.EventDate)
		}
		e.DueDate = due
		if e.Corrects != 0 {
			c := v.Cases[e.Corrects]
			var sentBack LabStep
			for _, s := range c.Steps {
				if !s.Voided && s.Date < e.EventDate {
					return nil, fmt.Errorf("the case already has a %s stage on %s, before this sending date", s.Stage, s.Date)
				}
				if !s.Voided && s.Stage == StageReturned {
					sentBack = s
				}
			}
			// After a sent-back stage the board goes by that stage's due date, so a
			// new date here would be saved and then ignored. Keep the first sending's.
			if sentBack.Seq != 0 {
				if e.DueDate != c.DueDate {
					return nil, fmt.Errorf("case %s was sent back on %s (entry #%d) with a due date of %s, and the board goes by that date: to change it, void entry %d under Record & settings and record the sent-back stage again with the right date", CaseLabel(c.ID), sentBack.Date, sentBack.Seq, c.DueDate, sentBack.Seq)
				}
				prev, _ := l.bySeq(e.Corrects)
				if cs := v.Corrected[e.Corrects]; len(cs) > 0 {
					prev, _ = l.bySeq(cs[len(cs)-1])
				}
				e.DueDate = prev.DueDate
			}
		}

	case KindLabEvent:
		c := v.Cases[e.Ref]
		if c == nil || c.Voided {
			return nil, fmt.Errorf("lab case %d is not on the board", e.Ref)
		}
		if !slices.Contains(transitions[c.Stage], e.Stage) {
			return nil, fmt.Errorf("case %s is %s; next it can only be %s", CaseLabel(c.ID), stageText(c.Stage), strings.Join(transitions[c.Stage], ", "))
		}
		if e.EventDate < c.StageOn {
			return nil, fmt.Errorf("case %s reached its current stage on %s; this stage cannot be earlier", CaseLabel(c.ID), c.StageOn)
		}
		if e.Stage == StageReturned {
			due, err := ParseDate(e.DueDate)
			if err != nil {
				return nil, fmt.Errorf("the date the lab now promises it back: %w", err)
			}
			if due < e.EventDate {
				return nil, fmt.Errorf("due back %s is before it was sent back on %s", due, e.EventDate)
			}
			e.DueDate = due
		} else {
			e.DueDate = ""
		}
		if e.Stage == StageCancelled && e.Reason == "" {
			return nil, errors.New("say why the case was cancelled")
		}
		e.Patient = c.Patient

	case KindVoid:
		return nil, l.checkVoid(v, e)

	default:
		return nil, fmt.Errorf("%q is not something this tool records", e.Kind)
	}
	return warnings, nil
}

// samePhone compares the digits of two numbers, ignoring a country prefix:
// "+91 98450-12345" and "98450 12345" are one phone.
func samePhone(a, b string) bool {
	x, y := Key(a), Key(b)
	if len(x) < 7 || len(y) < 7 {
		return false
	}
	return strings.HasSuffix(x, y) || strings.HasSuffix(y, x)
}

func checkTooth(e *Entry) error {
	t, err := ParseTooth(int(e.Tooth))
	if err != nil {
		return err
	}
	s, err := ParseSurfaces(t, e.Surfaces)
	if err != nil {
		return err
	}
	e.Tooth, e.Surfaces = t, s
	return nil
}

func checkFee(e *Entry) error {
	c, err := ParseCurrency(string(e.Currency))
	if err != nil {
		return err
	}
	if e.FeeMinor < 0 || e.FeeMinor > maxMinor {
		return errors.New("a fee cannot be negative or that large")
	}
	e.Currency = c
	return nil
}

// checkVoid allows a void only of a live original entry that nothing live
// still depends on, and names whatever does.
func (l *Log) checkVoid(v *View, e *Entry) error {
	if e.Reason == "" {
		return errors.New("say why the entry was recorded in error")
	}
	target, ok := l.bySeq(e.Ref)
	switch {
	case !ok:
		return fmt.Errorf("there is no entry %d", e.Ref)
	case target.Kind == KindVoid:
		return errors.New("a void cannot be voided: record the entry again instead")
	case target.Corrects != 0:
		return fmt.Errorf("entry %d is a correction of entry %d: void entry %d itself, or correct it again", target.Seq, target.Corrects, target.Corrects)
	case v.Voided[target.Seq] != 0:
		return fmt.Errorf("entry %d is already voided", target.Seq)
	}
	var blockers []string
	for _, other := range l.Entries {
		if other.Kind == KindVoid || other.Corrects != 0 || v.Voided[other.Seq] != 0 || other.Seq == target.Seq {
			continue
		}
		if other.Ref == target.Seq || (target.Kind == KindPatient && other.Patient == target.Seq) || slices.Contains(other.Lines, target.Seq) {
			blockers = append(blockers, fmt.Sprintf("%d (%s)", other.Seq, other.Kind))
		}
	}
	if target.Kind == KindDone {
		if it := v.Items[target.Ref]; it != nil && it.BillSeq != 0 {
			blockers = append(blockers, fmt.Sprintf("%d (bill %d)", it.BillSeq, it.BillNo))
		}
	}
	if target.Kind == KindLabEvent {
		for _, s := range v.Cases[target.Ref].Steps {
			if !s.Voided && s.Seq > target.Seq {
				blockers = append(blockers, fmt.Sprintf("%d (later %s stage)", s.Seq, s.Stage))
			}
		}
	}
	if len(blockers) > 0 {
		return fmt.Errorf("entry %d cannot be voided while these entries still depend on it: %s. Void those first", target.Seq, strings.Join(blockers, ", "))
	}
	e.Patient, e.EventDate = target.Patient, ""
	return nil
}

func sortedItems(v *View) []*Item {
	out := make([]*Item, 0, len(v.Items))
	for _, it := range v.Items {
		out = append(out, it)
	}
	slices.SortFunc(out, func(a, b *Item) int { return a.ID - b.ID })
	return out
}

// ---------- verification ----------

// Verification is what re-walking the chain found.
type Verification struct {
	OK           bool   `json:"ok"`
	Entries      int    `json:"entries"`
	BreakAtSeq   int    `json:"breakAtSeq"`
	BreakAtIndex int    `json:"breakAtIndex"`
	Reason       string `json:"reason"`
	HeadHash     string `json:"headHash"`
}

// Verify re-walks the chain and names the first entry that does not hold up:
// altered (its hash no longer matches its content), removed or reordered (its
// previous hash no longer matches), or back-dated (recorded before the entry
// above it). Entries cut off the end leave nothing to disagree with; compare
// the head hash with one written down earlier to catch that.
func (l *Log) Verify() Verification {
	out := Verification{OK: true, Entries: len(l.Entries), HeadHash: GenesisHash}
	if n := len(l.Entries); n > 0 {
		out.HeadHash = l.Entries[n-1].Hash
	}
	prev := GenesisHash
	var prevTime time.Time
	for i, e := range l.Entries {
		fail := func(format string, args ...any) Verification {
			out.OK, out.BreakAtSeq, out.BreakAtIndex, out.Reason = false, e.Seq, i, fmt.Sprintf(format, args...)
			return out
		}
		if e.Seq != i+1 {
			return fail("the entry at position %d is numbered %d: an entry has been removed or inserted", i+1, e.Seq)
		}
		if e.PrevHash != prev {
			return fail("entry %d does not follow the entry before it: an entry has been removed, inserted or moved", e.Seq)
		}
		if e.ComputeHash() != e.Hash {
			return fail("entry %d has been altered since it was recorded: its content no longer matches its hash", e.Seq)
		}
		if i > 0 && e.RecordedAt.Before(prevTime) {
			return fail("entry %d is recorded earlier than entry %d: it has been back-dated", e.Seq, e.Seq-1)
		}
		prev, prevTime = e.Hash, e.RecordedAt
	}
	return out
}

func stageText(stage string) string {
	switch stage {
	case stageAtLab:
		return "at the lab"
	case StageTryIn:
		return "at the clinic for try-in"
	case StageReceived:
		return "received, not fitted"
	case StageFitted:
		return "fitted"
	case StageCancelled:
		return "cancelled"
	}
	return stage
}
