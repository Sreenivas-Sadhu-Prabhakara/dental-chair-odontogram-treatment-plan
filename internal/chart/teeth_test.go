package chart

import (
	"strings"
	"testing"
)

// Hazard 1: the wrong tooth. FDI and Universal must agree everywhere, invalid
// numbers must be refused, and the chart must be drawn from the dentist's side.

func TestUniversalAnchors(t *testing.T) {
	// The ADA glossary's anterior ranges (6–11 maxillary, 22–27 mandibular,
	// C–H and M–R primary) pin the canines; the rest pin the corners.
	cases := map[int]string{
		18: "1", 11: "8", 21: "9", 28: "16", 38: "17", 31: "24", 41: "25", 48: "32",
		13: "6", 23: "11", 33: "22", 43: "27", 16: "3", 36: "19", 46: "30",
		55: "A", 51: "E", 61: "F", 65: "J", 75: "K", 71: "O", 81: "P", 85: "T",
		53: "C", 63: "H", 73: "M", 83: "R",
	}
	for fdi, want := range cases {
		if got := Tooth(fdi).Universal(); got != want {
			t.Errorf("FDI %d: Universal %s, want %s", fdi, got, want)
		}
	}
}

func TestEveryToothHasOneUniversalNumber(t *testing.T) {
	seen := map[string]Tooth{}
	count := 0
	for _, primary := range []bool{false, true} {
		for _, row := range AllTeeth(primary) {
			for _, tooth := range row {
				count++
				if !tooth.Valid() {
					t.Fatalf("%d drawn on the chart but not valid", tooth)
				}
				u := tooth.Universal()
				if other, dup := seen[u]; dup {
					t.Fatalf("Universal %s given to both %d and %d", u, other, tooth)
				}
				seen[u] = tooth
			}
		}
	}
	if count != 52 {
		t.Fatalf("chart has %d teeth, want 32 permanent + 20 primary", count)
	}
}

func TestInvalidToothNumbersRefused(t *testing.T) {
	for _, n := range []int{9, 10, 19, 29, 39, 49, 56, 66, 76, 86, 90, 100, -11} {
		if _, err := ParseTooth(n); err == nil {
			t.Errorf("%d accepted as a tooth", n)
		}
	}
	if tooth, err := ParseTooth(0); err != nil || tooth != 0 {
		t.Errorf("0 (whole mouth) refused: %v", err)
	}
}

func TestChartIsDrawnFromTheDentistsSide(t *testing.T) {
	perm := AllTeeth(false)
	// The patient's right is on the viewer's left: upper row starts at 18 and
	// ends at 28; lower row starts at 48 and ends at 38.
	if perm[0][0] != 18 || perm[0][7] != 11 || perm[0][8] != 21 || perm[0][15] != 28 {
		t.Errorf("upper row %v", perm[0])
	}
	if perm[1][0] != 48 || perm[1][15] != 38 {
		t.Errorf("lower row %v", perm[1])
	}
	prim := AllTeeth(true)
	if prim[0][0] != 55 || prim[0][9] != 65 || prim[1][0] != 85 || prim[1][9] != 75 {
		t.Errorf("primary rows %v", prim)
	}
}

func TestNamesSayWhichSideFromThePatient(t *testing.T) {
	cases := map[int]string{16: "upper right first molar", 26: "upper left first molar",
		36: "lower left first molar", 46: "lower right first molar", 85: "lower right primary second molar", 0: "whole mouth / not one tooth"}
	for fdi, want := range cases {
		if got := Tooth(fdi).Name(); got != want {
			t.Errorf("%d: %q, want %q", fdi, got, want)
		}
	}
	if got := Tooth(14).Label(); got != "14 (Universal 5) upper right first premolar" {
		t.Errorf("label %q", got)
	}
}

// Hazard 2: a surface the tooth does not have.

func TestSurfaces(t *testing.T) {
	ok := map[string][2]any{"dom": {16, "MOD"}, "m o d b": {46, "MODB"}, "mi": {11, "MI"}, "L,B": {33, "BL"}, "": {16, ""}}
	for raw, c := range ok {
		got, err := ParseSurfaces(Tooth(c[0].(int)), raw)
		if err != nil || got != c[1] {
			t.Errorf("%q on %d: %q, %v; want %q", raw, c[0], got, err, c[1])
		}
	}
	bad := []struct {
		tooth int
		raw   string
		want  string
	}{
		{11, "O", "no occlusal surface"},
		{13, "MO", "no occlusal surface"},
		{16, "I", "no incisal edge"},
		{54, "I", "no incisal edge"},
		{16, "X", "not a surface"},
		{0, "M", "belong to a tooth"},
	}
	for _, c := range bad {
		_, err := ParseSurfaces(Tooth(c.tooth), c.raw)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q on %d: %v, want error containing %q", c.raw, c.tooth, err, c.want)
		}
	}
}
