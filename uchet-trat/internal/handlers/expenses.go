package handlers

import (
	"encoding/csv"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"uchet-trat/internal/models"
)

var amountPattern = regexp.MustCompile(`^[0-9]{1,7}([.,][0-9]{1,2})?$`)

func parseAmount(input string) (int64, bool) {
	if !amountPattern.MatchString(input) {
		return 0, false
	}
	whole, fraction, _ := strings.Cut(strings.Replace(input, ",", ".", 1), ".")
	rubles, _ := strconv.ParseInt(whole, 10, 64)
	cents, _ := strconv.ParseInt((fraction + "00")[:2], 10, 64)
	value := rubles*100 + cents
	return value, value > 0
}

func validDate(input string) bool {
	d, err := time.Parse(time.DateOnly, input)
	return err == nil && d.Year() >= 1900 && d.Year() <= 9999
}

func categoryID(raw string, categories []models.Category) int64 {
	id, _ := strconv.ParseInt(raw, 10, 64)
	for _, c := range categories {
		if c.ID == id {
			return id
		}
	}
	return 0
}

func positiveID(raw string) int64 {
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 1 {
		return 0
	}
	return n
}

func (s *Server) categories(w http.ResponseWriter, r *http.Request, p *page) bool {
	var err error
	p.Categories, err = s.repo.Categories(r.Context())
	if err != nil {
		s.failure(w, r, err)
	}
	return err == nil
}

func expenseValues(r *http.Request, categories []models.Category) (models.Expense, map[string]string, map[string]string) {
	values := map[string]string{}
	for _, field := range []string{"amount", "description", "date", "category", "frequency"} {
		values[field] = strings.TrimSpace(r.PostForm.Get(field))
	}
	errs := map[string]string{}
	var e models.Expense
	var ok bool
	e.Amount, ok = parseAmount(values["amount"])
	if !ok {
		errs["amount"] = "Введите сумму от 0,01 до 9 999 999,99 ₽, максимум два знака после запятой."
	}
	e.Description = values["description"]
	if n := utf8.RuneCountInString(e.Description); n < 1 || n > 160 || strings.IndexFunc(e.Description, unicode.IsControl) >= 0 {
		errs["description"] = "Введите описание от 1 до 160 символов в одну строку."
	}
	e.Date = values["date"]
	if !validDate(e.Date) {
		errs["date"] = "Укажите дату в формате ГГГГ-ММ-ДД начиная с 1900 года."
	}
	e.CategoryID = categoryID(values["category"], categories)
	if e.CategoryID == 0 {
		errs["category"] = "Выберите категорию из списка."
	}
	return e, values, errs
}

func filters(r *http.Request, categories []models.Category) (models.Filter, error) {
	q := r.URL.Query()
	f := models.Filter{CategoryID: categoryID(q.Get("category"), categories), From: q.Get("from"), To: q.Get("to")}
	if q.Get("category") != "" && f.CategoryID == 0 {
		return f, invalidInput("Выберите категорию из списка.")
	}
	if f.From != "" && !validDate(f.From) || f.To != "" && !validDate(f.To) {
		return f, invalidInput("Укажите корректные даты для фильтра.")
	}
	if f.From != "" && f.To != "" && f.From > f.To {
		return f, invalidInput("Дата начала должна быть раньше даты окончания или совпадать с ней.")
	}
	return f, nil
}

type invalidInput string

func (e invalidInput) Error() string { return string(e) }

func (s *Server) expenses(w http.ResponseWriter, r *http.Request) {
	s.expensesPage(w, r, http.StatusOK, page{})
}

func (s *Server) expensesPage(w http.ResponseWriter, r *http.Request, status int, p page) {
	if !s.materialize(w, r) {
		return
	}
	p.Title, p.Section = "Мои расходы", "expenses"
	p.Today = s.now().Format(time.DateOnly)
	p.Period = p.Today[:7]
	if p.Form == nil {
		p.Form = map[string]string{"date": p.Today}
	}
	if len(p.Categories) == 0 && !s.categories(w, r, &p) {
		return
	}
	q := r.URL.Query()
	for _, field := range []string{"category", "from", "to"} {
		p.Form["filter_"+field] = q.Get(field)
	}
	f, err := filters(r, p.Categories)
	if err != nil {
		p.Error = err.Error()
		status = http.StatusBadRequest
	} else {
		p.Expenses, err = s.repo.GetAll(r.Context(), user(r).ID, f)
		if err != nil {
			s.failure(w, r, err)
			return
		}
		for _, e := range p.Expenses {
			p.Total += e.Amount
		}
		p.Count = len(p.Expenses)
	}
	from, to := monthBounds(s.now())
	p.Budgets, err = s.repo.Budgets(r.Context(), user(r).ID, from, to)
	if err != nil {
		s.failure(w, r, err)
		return
	}
	switch q.Get("notice") {
	case "added":
		p.Notice = "Трата добавлена."
	case "edited":
		p.Notice = "Изменения сохранены."
	case "deleted":
		p.Notice = "Трата удалена."
	}
	s.render(w, r, status, "expenses", p)
}

func (s *Server) createExpense(w http.ResponseWriter, r *http.Request) {
	p := page{}
	if !s.categories(w, r, &p) {
		return
	}
	e, values, errs := expenseValues(r, p.Categories)
	if len(errs) > 0 {
		p.Form, p.Errors = values, errs
		s.expensesPage(w, r, http.StatusUnprocessableEntity, p)
		return
	}
	if err := s.repo.Create(r.Context(), user(r).ID, e); err != nil {
		s.failure(w, r, err)
		return
	}
	http.Redirect(w, r, "/expenses?notice=added", http.StatusSeeOther)
}

func (s *Server) editExpense(w http.ResponseWriter, r *http.Request) {
	id := positiveID(r.PathValue("id"))
	e, err := s.repo.GetByID(r.Context(), user(r).ID, id)
	if err != nil {
		s.failure(w, r, err)
		return
	}
	p := page{Title: "Редактировать трату", Section: "expenses", EditID: e.ID, Form: map[string]string{
		"amount": decimal(e.Amount), "category": strconv.FormatInt(e.CategoryID, 10), "date": e.Date, "description": e.Description,
	}}
	if s.categories(w, r, &p) {
		s.render(w, r, http.StatusOK, "edit", p)
	}
}

func (s *Server) updateExpense(w http.ResponseWriter, r *http.Request) {
	id := positiveID(r.PathValue("id"))
	p := page{Title: "Редактировать трату", Section: "expenses", EditID: id}
	if !s.categories(w, r, &p) {
		return
	}
	e, values, errs := expenseValues(r, p.Categories)
	if len(errs) > 0 {
		if _, err := s.repo.GetByID(r.Context(), user(r).ID, id); err != nil {
			s.failure(w, r, err)
			return
		}
		p.Form, p.Errors = values, errs
		s.render(w, r, http.StatusUnprocessableEntity, "edit", p)
		return
	}
	e.ID = id
	if err := s.repo.Update(r.Context(), user(r).ID, e); err != nil {
		s.failure(w, r, err)
		return
	}
	http.Redirect(w, r, "/expenses?notice=edited", http.StatusSeeOther)
}

func (s *Server) deleteExpense(w http.ResponseWriter, r *http.Request) {
	if err := s.repo.Delete(r.Context(), user(r).ID, positiveID(r.PathValue("id"))); err != nil {
		s.failure(w, r, err)
		return
	}
	http.Redirect(w, r, "/expenses?notice=deleted", http.StatusSeeOther)
}

func csvText(value string) string {
	trimmed := strings.TrimLeftFunc(value, unicode.IsSpace)
	if strings.HasPrefix(value, "\t") || strings.HasPrefix(value, "\r") || strings.HasPrefix(value, "\n") ||
		trimmed != "" && strings.ContainsRune("=+-@＝＋－＠", []rune(trimmed)[0]) {
		return "'" + value
	}
	return value
}

func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	if !s.materialize(w, r) {
		return
	}
	expenses, err := s.repo.GetAll(r.Context(), user(r).ID, models.Filter{})
	if err != nil {
		s.failure(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="expenses-`+s.now().Format(time.DateOnly)+`.csv"`)
	_, _ = w.Write([]byte("\ufeff"))
	writer := csv.NewWriter(w)
	writer.UseCRLF = true
	_ = writer.Write([]string{"Дата", "Категория", "Описание", "Сумма (RUB)"})
	for _, e := range expenses {
		if err := writer.Write([]string{e.Date, csvText(e.Category), csvText(e.Description), decimal(e.Amount)}); err != nil {
			return
		}
	}
	writer.Flush()
}
