// Package chart is the clinic's record: patients, tooth-by-tooth findings,
// planned and completed procedures, bills and dental-lab cases, kept as one
// append-only, hash-chained log. Everything the interface shows is derived by
// replaying that log; nothing is stored as a running total.
package chart

import (
	"fmt"
	"strings"
)

// Tooth is a tooth in FDI two-digit notation (ISO 3950): the first digit is the
// quadrant, the second the position counted from the midline. 0 means the item
// is not about one tooth (a scaling, an OPG, a consultation).
//
// FDI is the only form the tool stores. The Universal number is derived from it
// for display, never typed in, so a "14" can never be read in the wrong system.
type Tooth int

// ParseTooth accepts a stored FDI number and refuses anything that is not a
// real tooth, such as 19, 29 or 56.
func ParseTooth(n int) (Tooth, error) {
	if n == 0 {
		return 0, nil
	}
	t := Tooth(n)
	if !t.Valid() {
		return 0, fmt.Errorf("%d is not a tooth in FDI notation: permanent teeth are 11–18, 21–28, 31–38, 41–48 and primary teeth 51–55, 61–65, 71–75, 81–85", n)
	}
	return t, nil
}

func (t Tooth) quadrant() int { return int(t) / 10 }
func (t Tooth) position() int { return int(t) % 10 }

// Primary reports a milk tooth (quadrants 5 to 8).
func (t Tooth) Primary() bool { return t.quadrant() >= 5 }

// Valid reports whether t is a real FDI tooth number.
func (t Tooth) Valid() bool {
	q, p := t.quadrant(), t.position()
	switch {
	case q >= 1 && q <= 4:
		return p >= 1 && p <= 8
	case q >= 5 && q <= 8:
		return p >= 1 && p <= 5
	}
	return false
}

// Anterior is an incisor or a canine: it has an incisal edge, not an occlusal surface.
func (t Tooth) Anterior() bool { return t.position() <= 3 }

// Universal is the American Dental Association's Universal number: 1–32 for
// permanent teeth, A–T for primary, counted from the patient's upper right.
func (t Tooth) Universal() string {
	if !t.Valid() {
		return ""
	}
	p := t.position()
	switch t.quadrant() {
	case 1:
		return fmt.Sprint(9 - p)
	case 2:
		return fmt.Sprint(8 + p)
	case 3:
		return fmt.Sprint(25 - p)
	case 4:
		return fmt.Sprint(24 + p)
	case 5:
		return string(rune('A' + 5 - p))
	case 6:
		return string(rune('A' + 4 + p))
	case 7:
		return string(rune('A' + 15 - p))
	case 8:
		return string(rune('A' + 14 + p))
	}
	return ""
}

var permanentNames = [...]string{"", "central incisor", "lateral incisor", "canine", "first premolar", "second premolar", "first molar", "second molar", "third molar"}
var primaryNames = [...]string{"", "central incisor", "lateral incisor", "canine", "first molar", "second molar"}

// Name is the plain description, from the patient's side: "upper right first molar".
func (t Tooth) Name() string {
	if t == 0 {
		return "whole mouth / not one tooth"
	}
	if !t.Valid() {
		return "not a tooth"
	}
	q := (t.quadrant()-1)%4 + 1
	arch := map[int]string{1: "upper right", 2: "upper left", 3: "lower left", 4: "lower right"}[q]
	if t.Primary() {
		return arch + " primary " + primaryNames[t.position()]
	}
	return arch + " " + permanentNames[t.position()]
}

// Label is what every list, bill and history line prints: both numbers and the
// name, so a reader who thinks in the other system is not misled.
func (t Tooth) Label() string {
	if t == 0 {
		return t.Name()
	}
	return fmt.Sprintf("%d (Universal %s) %s", int(t), t.Universal(), t.Name())
}

// surfaceOrder is the order surfaces are written in, so "dom" and "MOD" are the same record.
const surfaceOrder = "MOIDBL"

// SurfaceNames explains each letter. B covers buccal, labial and facial; L
// covers lingual and palatal.
var SurfaceNames = map[byte]string{
	'M': "mesial", 'O': "occlusal", 'I': "incisal", 'D': "distal",
	'B': "buccal / labial", 'L': "lingual / palatal",
}

// ParseSurfaces normalises the surfaces typed for a tooth and refuses a surface
// the tooth does not have: an incisor has no occlusal surface, a molar no incisal edge.
func ParseSurfaces(t Tooth, raw string) (string, error) {
	seen := map[byte]bool{}
	for _, r := range strings.ToUpper(raw) {
		if r == ' ' || r == ',' || r == '-' || r == '/' {
			continue
		}
		if r > 127 || !strings.ContainsRune(surfaceOrder, r) {
			return "", fmt.Errorf("%q is not a surface: use M, O, I, D, B or L", string(r))
		}
		seen[byte(r)] = true
	}
	if len(seen) == 0 {
		return "", nil
	}
	if t == 0 {
		return "", fmt.Errorf("surfaces belong to a tooth: pick the tooth, or leave the surfaces empty for a whole-mouth item")
	}
	if seen['O'] && t.Anterior() {
		return "", fmt.Errorf("tooth %d is an incisor or canine and has no occlusal surface: use I (incisal)", int(t))
	}
	if seen['I'] && !t.Anterior() {
		return "", fmt.Errorf("tooth %d is a premolar or molar and has no incisal edge: use O (occlusal)", int(t))
	}
	var b strings.Builder
	for i := 0; i < len(surfaceOrder); i++ {
		if seen[surfaceOrder[i]] {
			b.WriteByte(surfaceOrder[i])
		}
	}
	return b.String(), nil
}

// AllTeeth lists every FDI tooth in chart order, as the dentist faces the
// patient: the patient's right is on the viewer's left. Upper arch 18→11 then
// 21→28; lower arch 48→41 then 31→38.
func AllTeeth(primary bool) [][]Tooth {
	n := 8
	base := 0
	if primary {
		n, base = 5, 4
	}
	row := func(qLeftOfViewer, qRightOfViewer int) []Tooth {
		var out []Tooth
		for p := n; p >= 1; p-- {
			out = append(out, Tooth((qLeftOfViewer+base)*10+p))
		}
		for p := 1; p <= n; p++ {
			out = append(out, Tooth((qRightOfViewer+base)*10+p))
		}
		return out
	}
	return [][]Tooth{row(1, 2), row(4, 3)}
}
