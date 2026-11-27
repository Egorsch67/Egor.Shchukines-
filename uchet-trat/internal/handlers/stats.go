package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

func monthBounds(today time.Time) (string, string) {
	first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	return first.Format(time.DateOnly), first.AddDate(0, 1, -1).Format(time.DateOnly)
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	today := s.now()
	from, to := monthBounds(today)
	s.render(w, r, http.StatusOK, "stats", page{Title: "Статистика", Section: "stats", Year: today.Year(),
		Form: map[string]string{"from": from, "to": to}})
}

func (s *Server) byCategory(w http.ResponseWriter, r *http.Request) {
	defaultFrom, defaultTo := monthBounds(s.now())
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if from == "" && to == "" {
		from, to = defaultFrom, defaultTo
	} else {
		if from == "" {
			from = "1900-01-01"
		}
		if to == "" {
			to = "9999-12-31"
		}
	}
	if !validDate(from) || !validDate(to) || from > to {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Укажите корректный период."})
		return
	}
	if !s.materialize(w, r) {
		return
	}
	totals, err := s.repo.ByCategory(r.Context(), user(r).ID, from, to)
	if err != nil {
		s.failure(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, totals)
}

func (s *Server) byMonth(w http.ResponseWriter, r *http.Request) {
	year := s.now().Year()
	if raw := r.URL.Query().Get("year"); raw != "" {
		var err error
		year, err = strconv.Atoi(raw)
		if err != nil || year < 1900 || year > 9999 || len(raw) != 4 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Введите год от 1900 до 9999."})
			return
		}
	}
	if !s.materialize(w, r) {
		return
	}
	totals, err := s.repo.ByMonth(r.Context(), user(r).ID, fmt.Sprintf("%04d-01-01", year), fmt.Sprintf("%04d-12-31", year))
	if err != nil {
		s.failure(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, totals)
}
