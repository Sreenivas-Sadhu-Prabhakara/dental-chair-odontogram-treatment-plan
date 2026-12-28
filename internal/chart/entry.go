package chart

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Kind is what an entry records.
type Kind string

const (
	KindPatient  Kind = "patient"   // a patient registered
	KindFinding  Kind = "finding"   // something seen on a tooth
	KindPlan     Kind = "plan"      // a procedure planned, with its quoted fee
	KindDone     Kind = "done"      // a planned procedure completed
	KindCancel   Kind = "cancel"    // a planned procedure the patient will not have
	KindBill     Kind = "bill"      // completed procedures billed
	KindFee      Kind = "fee"       // the clinic's price for a procedure code
	KindLabCase  Kind = "lab-case"  // work sent to a dental lab
	KindLabEvent Kind = "lab-event" // a later stage of a lab case
	KindVoid     Kind = "void"      // an earlier entry was recorded in error
)

// Lab stages a lab-event entry can record.
const (
	StageTryIn     = "try-in"    // back at the clinic for a try-in
	StageReturned  = "returned"  // sent back to the lab after a try-in or for a remake
	StageReceived  = "received"  // the finished work is at the clinic
	StageFitted    = "fitted"    // fitted in the patient's mouth
	StageCancelled = "cancelled" // the case was abandoned
	stageAtLab     = "at-lab"    // derived only: the work is at the lab
)

// Conditions a finding can record. They describe what was seen; the tool draws
// no clinical conclusion from them except that a missing tooth cannot take a filling.
var Conditions = map[string]string{
	"caries":      "Caries",
	"restoration": "Existing restoration / filling",
	"crown":       "Existing crown",
	"rct":         "Root canal treated",
	"missing":     "Missing / extracted",
	"fracture":    "Fracture",
	"implant":     "Implant",
	"mobility":    "Mobility",
	"other":       "Other (see note)",
}

// Entry is one line of the log. Which fields mean anything depends on Kind.
// Seq, RecordedAt, PrevHash and Hash are set by the log, never by the caller.
//
// RecordedAt is when the tool wrote the entry. EventDate is the date the user
// says the thing happened. The two are separate fields and both are hashed.
type Entry struct {
	Seq        int       `json:"seq"`
	RecordedAt time.Time `json:"recordedAt"`
	Kind       Kind      `json:"kind"`
	EventDate  string    `json:"eventDate,omitempty"`

	Patient int   `json:"patient,omitempty"` // seq of the patient entry
	Ref     int   `json:"ref,omitempty"`     // the entry this one acts on
	Lines   []int `json:"lines,omitempty"`   // bill: the plan items billed

	Name      string `json:"name,omitempty"` // patient name, or procedure name
	BirthYear int    `json:"birthYear,omitempty"`
	Phone     string `json:"phone,omitempty"`
	FileNo    string `json:"fileNo,omitempty"`

	Tooth     Tooth   `json:"tooth,omitempty"`
	Teeth     []Tooth `json:"teeth,omitempty"`
	Surfaces  string  `json:"surfaces,omitempty"`
	Condition string  `json:"condition,omitempty"`

	Code     string   `json:"code,omitempty"`
	FeeMinor int64    `json:"feeMinor,omitempty"`
	Currency Currency `json:"currency,omitempty"`
	Total    int64    `json:"totalMinor,omitempty"`

	Lab      string `json:"lab,omitempty"`
	WorkType string `json:"workType,omitempty"`
	Material string `json:"material,omitempty"`
	Shade    string `json:"shade,omitempty"`
	Batch    string `json:"batch,omitempty"`
	Stage    string `json:"stage,omitempty"`
	DueDate  string `json:"dueDate,omitempty"`

	Note     string `json:"note,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Corrects int    `json:"corrects,omitempty"` // this entry replaces the content of that one

	PrevHash string `json:"prevHash"`
	Hash     string `json:"hash"`
}

// GenesisHash is the previous hash of the first entry.
const GenesisHash = "0000000000000000000000000000000000000000000000000000000000000000"

// canonicalVersion tags the hashed form. If a field is ever added, old entries
// keep hashing under this tag and new ones get a new tag.
const canonicalVersion = "dco-entry-v1"

// canonical is the exact bytes hashed: hand-written, length-prefixed, so a
// library change in JSON encoding cannot break a chain nobody touched, and
// "ab"+"c" cannot be passed off as "a"+"bc".
func (e Entry) canonical() []byte {
	var b strings.Builder
	field := func(key, value string) {
		fmt.Fprintf(&b, "%s:%d:%s\n", key, len(value), value)
	}
	ints := func(xs []int) string {
		s := make([]string, len(xs))
		for i, x := range xs {
			s[i] = strconv.Itoa(x)
		}
		return strings.Join(s, ",")
	}
	teeth := make([]int, len(e.Teeth))
	for i, t := range e.Teeth {
		teeth[i] = int(t)
	}
	b.WriteString(canonicalVersion + "\n")
	field("seq", strconv.Itoa(e.Seq))
	field("recordedAt", e.RecordedAt.UTC().Format(time.RFC3339))
	field("kind", string(e.Kind))
	field("eventDate", e.EventDate)
	field("patient", strconv.Itoa(e.Patient))
	field("ref", strconv.Itoa(e.Ref))
	field("lines", ints(e.Lines))
	field("name", e.Name)
	field("birthYear", strconv.Itoa(e.BirthYear))
	field("phone", e.Phone)
	field("fileNo", e.FileNo)
	field("tooth", strconv.Itoa(int(e.Tooth)))
	field("teeth", ints(teeth))
	field("surfaces", e.Surfaces)
	field("condition", e.Condition)
	field("code", e.Code)
	field("feeMinor", strconv.FormatInt(e.FeeMinor, 10))
	field("currency", string(e.Currency))
	field("totalMinor", strconv.FormatInt(e.Total, 10))
	field("lab", e.Lab)
	field("workType", e.WorkType)
	field("material", e.Material)
	field("shade", e.Shade)
	field("batch", e.Batch)
	field("stage", e.Stage)
	field("dueDate", e.DueDate)
	field("note", e.Note)
	field("reason", e.Reason)
	field("corrects", strconv.Itoa(e.Corrects))
	field("prevHash", e.PrevHash)
	return []byte(b.String())
}

// ComputeHash is SHA-256 over the previous hash and this entry's content.
func (e Entry) ComputeHash() string {
	sum := sha256.Sum256(e.canonical())
	return hex.EncodeToString(sum[:])
}

// ---------- dates ----------

const dateLayout = "2006-01-02"

// ParseDate checks a YYYY-MM-DD date and returns it unchanged.
func ParseDate(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return "", fmt.Errorf("%q is not a date: use YYYY-MM-DD", raw)
	}
	if t.Year() < 1900 {
		return "", fmt.Errorf("%q is too far in the past to be a clinic date", raw)
	}
	return s, nil
}

// DateOf is the calendar date of a moment, in the clinic's local time.
func DateOf(t time.Time) string { return t.Local().Format(dateLayout) }

// DaysBetween is to minus from, in whole calendar days. Both are valid dates.
func DaysBetween(from, to string) int {
	a, _ := time.Parse(dateLayout, from)
	b, _ := time.Parse(dateLayout, to)
	return int(b.Sub(a).Hours() / 24)
}
