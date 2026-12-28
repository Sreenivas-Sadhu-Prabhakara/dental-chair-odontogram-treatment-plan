package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

type harness struct {
	t     *testing.T
	srv   *Server
	clock time.Time
	path  string
}

func newHarness(t *testing.T) *harness {
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, path: path, clock: time.Date(2026, 12, 20, 9, 0, 0, 0, time.Local)}
	ui := fstest.MapFS{"index.html": {Data: []byte("<!DOCTYPE html><title>x</title>")}}
	h.srv = NewServer(store, ui, func() time.Time { h.clock = h.clock.Add(time.Second); return h.clock })
	return h
}

func (h *harness) do(method, path string, body any) (int, map[string]any) {
	h.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	rec := httptest.NewRecorder()
	h.srv.ServeHTTP(rec, httptest.NewRequest(method, path, &buf))
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (h *harness) entry(e map[string]any) map[string]any {
	h.t.Helper()
	code, out := h.do("POST", "/api/entry", map[string]any{"entry": e})
	if code != 200 {
		h.t.Fatalf("%v: %d %v", e["kind"], code, out["error"])
	}
	return out
}

func seq(out map[string]any) int { return int(out["entry"].(map[string]any)["seq"].(float64)) }

func TestWholeVisitThroughTheAPI(t *testing.T) {
	h := newHarness(t)
	p := seq(h.entry(map[string]any{"kind": "patient", "name": "Asha Rao", "birthYear": 1980}))

	code, out := h.do("POST", "/api/entry", map[string]any{"entry": map[string]any{"kind": "patient", "name": "ASHA RAO"}})
	if code != http.StatusConflict || len(out["similar"].([]any)) != 1 {
		t.Fatalf("look-alike patient: %d %v", code, out)
	}

	h.entry(map[string]any{"kind": "finding", "patient": p, "tooth": 36, "surfaces": "do", "condition": "caries", "eventDate": "2026-12-20"})
	rct := seq(h.entry(map[string]any{"kind": "plan", "patient": p, "tooth": 36, "code": "RCT", "name": "Root canal", "feeMinor": 450000, "currency": "INR", "eventDate": "2026-12-20"}))
	crown := seq(h.entry(map[string]any{"kind": "plan", "patient": p, "tooth": 36, "code": "CRN", "name": "Zirconia crown", "feeMinor": 1200000, "currency": "INR", "eventDate": "2026-12-20"}))
	h.entry(map[string]any{"kind": "done", "ref": rct, "eventDate": "2026-12-20"})

	code, out = h.do("POST", "/api/entry", map[string]any{"entry": map[string]any{"kind": "bill", "patient": p, "lines": []int{rct, crown}, "eventDate": "2026-12-20"}})
	if code != 400 || !strings.Contains(out["error"].(string), "not done") {
		t.Fatalf("billing undone work: %d %v", code, out)
	}
	bill := h.entry(map[string]any{"kind": "bill", "patient": p, "lines": []int{rct}, "eventDate": "2026-12-20"})
	if bill["entry"].(map[string]any)["totalMinor"].(float64) != 450000 {
		t.Fatalf("bill %v", bill)
	}

	lab := seq(h.entry(map[string]any{"kind": "lab-case", "patient": p, "teeth": []int{36}, "workType": "Crown", "lab": "Smile Lab",
		"material": "Zirconia", "shade": "A2", "batch": "ZR-2291", "eventDate": "2026-12-15", "dueDate": "2026-12-19"}))

	_, sum := h.do("GET", "/api/patient?id=P-"+itoa(p), nil)
	if sum["estimate"] != "₹16,500.00" || sum["billed"] != "₹4,500.00" || sum["toDo"] != "₹12,000.00" {
		t.Fatalf("summary totals %v %v %v", sum["estimate"], sum["billed"], sum["toDo"])
	}
	_, board := h.do("GET", "/api/board", nil)
	rows := board["rows"].([]any)
	first := rows[0].(map[string]any)
	if first["level"] != "red" || !strings.Contains(first["status"].(string), "1 day late") {
		t.Fatalf("overdue case: %v", first)
	}
	_, found := h.do("GET", "/api/batch?q=zr2291", nil)
	if len(found["matches"].([]any)) != 1 {
		t.Fatalf("batch %v", found)
	}
	h.entry(map[string]any{"kind": "lab-event", "ref": lab, "stage": "received", "eventDate": "2026-12-20"})

	_, st := h.do("GET", "/api/state", nil)
	if !st["verify"].(map[string]any)["ok"].(bool) || st["entries"].(float64) != 8 || st["overdue"].(float64) != 0 {
		t.Fatalf("state %v %v %v", st["verify"], st["entries"], st["overdue"])
	}

	// Everything survives a restart.
	store, err := OpenStore(h.path)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(store.file.Entries); n != 8 || !store.file.Verify().OK {
		t.Fatalf("reopened with %d entries", n)
	}
}

func TestUnknownFieldsAndBadSettingsRefused(t *testing.T) {
	h := newHarness(t)
	code, _ := h.do("POST", "/api/entry", map[string]any{"entry": map[string]any{"kind": "patient", "name": "x", "balance": 5}})
	if code != 400 {
		t.Fatalf("unknown field accepted: %d", code)
	}
	code, _ = h.do("PUT", "/api/settings", map[string]any{"clinic": "x", "currency": "USD", "waitDays": 14})
	if code != 400 {
		t.Fatalf("USD accepted: %d", code)
	}
	code, out := h.do("PUT", "/api/settings", map[string]any{"clinic": "  Smile   Dental ", "currency": "php", "waitDays": 10})
	if code != 200 || out["settings"].(map[string]any)["currency"] != "PHP" || out["settings"].(map[string]any)["clinic"] != "Smile Dental" {
		t.Fatalf("settings %d %v", code, out)
	}
	// The client cannot set the hash, sequence or a bill total.
	out = h.entry(map[string]any{"kind": "patient", "name": "Joseph", "seq": 99, "hash": "abc"})
	if seq(out) != 1 {
		t.Fatalf("client chose seq %d", seq(out))
	}
}

func TestDamagedFileRefused(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"empty.json": "", "cut.json": `{"settings":{},"entries":[{"seq":1,`, "other.json": `{"permits":[]}`} {
		path := filepath.Join(dir, name)
		_ = os.WriteFile(path, []byte(content), 0o600)
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s opened as an empty record", name)
		}
	}
}

func TestFailedSaveChangesNothing(t *testing.T) {
	h := newHarness(t)
	h.entry(map[string]any{"kind": "patient", "name": "Asha"})
	dir := filepath.Dir(h.path)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Skip(err)
	}
	defer os.Chmod(dir, 0o700)
	code, _ := h.do("POST", "/api/entry", map[string]any{"entry": map[string]any{"kind": "patient", "name": "Joseph"}})
	if code == 200 {
		t.Skip("directory still writable (running as root?)")
	}
	_, st := h.do("GET", "/api/state", nil)
	if st["entries"].(float64) != 1 {
		t.Fatalf("memory changed although the save failed: %v entries", st["entries"])
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }
