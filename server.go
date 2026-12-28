package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/dental-chair-odontogram-treatment-plan/internal/chart"
)

const maxBodyBytes = 1 << 20

// Server is the local interface and its JSON API over one Store. Everything is
// same-origin on the loopback address; nothing leaves the machine.
type Server struct {
	store *Store
	ui    fs.FS
	now   func() time.Time
	mux   *http.ServeMux
}

// NewServer builds the router. now is the clock, read afresh on every request.
func NewServer(store *Store, ui fs.FS, now func() time.Time) *Server {
	s := &Server{store: store, ui: ui, now: now, mux: http.NewServeMux()}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/patient", s.handlePatient)
	s.mux.HandleFunc("GET /api/board", s.handleBoard)
	s.mux.HandleFunc("GET /api/batch", s.handleBatch)
	s.mux.HandleFunc("GET /api/log", s.handleLog)
	s.mux.HandleFunc("POST /api/entry", s.handleEntry)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) today() string { return chart.DateOf(s.now()) }

type toothInfo struct {
	FDI       int    `json:"fdi"`
	Universal string `json:"universal"`
	Name      string `json:"name"`
	Anterior  bool   `json:"anterior"`
}

type stateResponse struct {
	Today      string             `json:"today"`
	DataFile   string             `json:"dataFile"`
	Settings   Settings           `json:"settings"`
	Patients   []chart.Patient    `json:"patients"`
	Fees       []chart.Fee        `json:"fees"`
	Conditions map[string]string  `json:"conditions"`
	Permanent  [][]toothInfo      `json:"permanent"`
	Primary    [][]toothInfo      `json:"primary"`
	Verify     chart.Verification `json:"verify"`
	Anomalies  []string           `json:"anomalies"`
	Entries    int                `json:"entries"`
	OpenCases  int                `json:"openCases"`
	Overdue    int                `json:"overdue"`
}

func layout(primary bool) [][]toothInfo {
	var out [][]toothInfo
	for _, row := range chart.AllTeeth(primary) {
		var r []toothInfo
		for _, t := range row {
			r = append(r, toothInfo{FDI: int(t), Universal: t.Universal(), Name: t.Name(), Anterior: t.Anterior()})
		}
		out = append(out, r)
	}
	return out
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	today := s.today()
	out := stateResponse{Today: today, DataFile: s.store.Path(), Patients: []chart.Patient{}, Fees: []chart.Fee{},
		Conditions: chart.Conditions, Permanent: layout(false), Primary: layout(true), Anomalies: []string{}}
	s.store.Read(func(f *File) {
		out.Settings = f.Settings
		out.Entries = len(f.Entries)
		out.Verify = f.Verify()
		v := chart.Replay(f.Entries)
		out.Anomalies = append(out.Anomalies, v.Anomalies...)
		for _, p := range v.Patients {
			if !p.Voided {
				out.Patients = append(out.Patients, *p)
			}
		}
		for _, fee := range v.Fees {
			out.Fees = append(out.Fees, *fee)
		}
		board := chart.LabBoard(v, today, f.Settings.WaitDays)
		out.OpenCases, out.Overdue = board.Open, board.Counts[chart.LevelRed]
	})
	slices.SortFunc(out.Patients, func(a, b chart.Patient) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	slices.SortFunc(out.Fees, func(a, b chart.Fee) int { return strings.Compare(a.Code, b.Code) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePatient(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("id")), "P-"))
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("which patient? give an id such as P-3"))
		return
	}
	var out chart.Summary
	s.store.Read(func(f *File) {
		out, err = chart.PatientSummary(chart.Replay(f.Entries), id, s.today(), f.Settings.WaitDays)
	})
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	var out chart.Board
	s.store.Read(func(f *File) { out = chart.LabBoard(chart.Replay(f.Entries), s.today(), f.Settings.WaitDays) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleBatch(w http.ResponseWriter, r *http.Request) {
	var out chart.BatchSearch
	var err error
	s.store.Read(func(f *File) { out, err = chart.FindBatch(chart.Replay(f.Entries), r.URL.Query().Get("q")) })
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type logResponse struct {
	Entries   []chart.Entry `json:"entries"`
	Voided    map[int]int   `json:"voided"`
	Corrected map[int][]int `json:"corrected"`
}

func (s *Server) handleLog(w http.ResponseWriter, r *http.Request) {
	out := logResponse{Entries: []chart.Entry{}}
	s.store.Read(func(f *File) {
		out.Entries = append(out.Entries, f.Entries...)
		v := chart.Replay(f.Entries)
		out.Voided, out.Corrected = v.Voided, v.Corrected
	})
	slices.Reverse(out.Entries) // newest first
	writeJSON(w, http.StatusOK, out)
}

type entryRequest struct {
	Entry   chart.Entry `json:"entry"`
	Confirm bool        `json:"confirm"`
}

type entryResponse struct {
	Entry    chart.Entry `json:"entry"`
	Warnings []string    `json:"warnings"`
}

func (s *Server) handleEntry(w http.ResponseWriter, r *http.Request) {
	var in entryRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := entryResponse{Warnings: []string{}}
	err := s.store.Write(func(f *File) error {
		e, warnings, err := f.Append(in.Entry, s.now(), in.Confirm)
		out.Entry = e
		out.Warnings = append(out.Warnings, warnings...)
		return err
	})
	var look *chart.LookalikeError
	if errors.As(err, &look) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "similar": look.Similar})
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	c, err := chart.ParseCurrency(string(in.Currency))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if in.WaitDays < 1 || in.WaitDays > 365 {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%d days is not a waiting limit: give 1 to 365", in.WaitDays))
		return
	}
	in.Currency = c
	in.Clinic = strings.Join(strings.Fields(in.Clinic), " ")
	if len(in.Clinic) > 200 {
		writeError(w, http.StatusBadRequest, errors.New("the clinic name is too long"))
		return
	}
	if err := s.store.Write(func(f *File) error { f.Settings = in; return nil }); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.handleState(w, r)
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
