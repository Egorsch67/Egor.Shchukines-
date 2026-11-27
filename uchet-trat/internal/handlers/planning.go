package handlers

import (
	"net/http"
	"strings"
	"time"

	"uchet-trat/internal/models"
)

func (s *Server) planning(w http.ResponseWriter, r *http.Request) {
	s.planningPage(w, r, http.StatusOK, page{})
}

func (s *Server) planningPage(w http.ResponseWriter, r *http.Request, status int, p page) {
	if !s.materialize(w, r) {
		return
	}
	p.Title, p.Section = "Планирование", "planning"
	now := s.now()
	p.Period, p.Today = now.Format("01.2006"), now.Format(time.DateOnly)
	if p.Form == nil {
		p.Form = map[string]string{}
	}
	if len(p.Categories) == 0 && !s.categories(w, r, &p) {
		return
	}
	from, to := monthBounds(now)
	id := user(r).ID
	var err error
	p.Budgets, err = s.repo.Budgets(r.Context(), id, from, to)
	if err != nil {
		s.failure(w, r, err)
		return
	}
	p.Recurring, err = s.repo.Recurring(r.Context(), id)
	if err != nil {
		s.failure(w, r, err)
		return
	}
	switch r.URL.Query().Get("notice") {
	case "limit":
		p.Notice = "Лимит сохранён."
	case "removed":
		p.Notice = "Лимит удалён."
	case "scheduled":
		p.Notice = "Регулярная трата запланирована."
	case "stopped":
		p.Notice = "Повторение остановлено. Записанные траты сохранены."
	}
	s.render(w, r, status, "planning", p)
}

func (s *Server) setBudget(w http.ResponseWriter, r *http.Request) {
	p := page{Form: map[string]string{
		"budget_amount": strings.TrimSpace(r.PostForm.Get("amount")), "budget_category": r.PostForm.Get("category"),
	}, Errors: map[string]string{}}
	if !s.categories(w, r, &p) {
		return
	}
	limit, ok := parseAmount(p.Form["budget_amount"])
	if !ok {
		p.Errors["budget_amount"] = "Введите лимит от 0,01 до 9 999 999,99 ₽."
	}
	category := categoryID(p.Form["budget_category"], p.Categories)
	if category == 0 {
		p.Errors["budget_category"] = "Выберите категорию."
	}
	if len(p.Errors) > 0 {
		s.planningPage(w, r, http.StatusUnprocessableEntity, p)
		return
	}
	if err := s.repo.SetBudget(r.Context(), user(r).ID, category, limit); err != nil {
		s.failure(w, r, err)
		return
	}
	http.Redirect(w, r, "/planning?notice=limit", http.StatusSeeOther)
}

func (s *Server) deleteBudget(w http.ResponseWriter, r *http.Request) {
	if err := s.repo.DeleteBudget(r.Context(), user(r).ID, positiveID(r.PathValue("id"))); err != nil {
		s.failure(w, r, err)
		return
	}
	http.Redirect(w, r, "/planning?notice=removed", http.StatusSeeOther)
}

func (s *Server) createRecurring(w http.ResponseWriter, r *http.Request) {
	p := page{}
	if !s.categories(w, r, &p) {
		return
	}
	e, values, errs := expenseValues(r, p.Categories)
	earliest := s.now().AddDate(-5, 0, 0).Format(time.DateOnly)
	if e.Date < earliest {
		errs["date"] = "Дата начала может быть не более пяти лет назад."
	}
	if values["frequency"] != "weekly" && values["frequency"] != "monthly" {
		errs["frequency"] = "Выберите периодичность."
	}
	if len(errs) > 0 {
		p.Form, p.Errors = values, errs
		s.planningPage(w, r, http.StatusUnprocessableEntity, p)
		return
	}
	rule := models.Recurring{Expense: e, Frequency: values["frequency"], Start: e.Date}
	if err := s.repo.CreateRecurring(r.Context(), user(r).ID, rule); err != nil {
		s.failure(w, r, err)
		return
	}
	http.Redirect(w, r, "/planning?notice=scheduled", http.StatusSeeOther)
}

func (s *Server) deleteRecurring(w http.ResponseWriter, r *http.Request) {
	if err := s.repo.DeleteRecurring(r.Context(), user(r).ID, positiveID(r.PathValue("id"))); err != nil {
		s.failure(w, r, err)
		return
	}
	http.Redirect(w, r, "/planning?notice=stopped", http.StatusSeeOther)
}
