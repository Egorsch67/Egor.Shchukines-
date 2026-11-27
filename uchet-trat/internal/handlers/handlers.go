package handlers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"uchet-trat/internal/config"
	"uchet-trat/internal/models"
	"uchet-trat/internal/repository"
	"uchet-trat/web"
)

type Server struct {
	repo      *repository.ExpenseRepository
	config    config.Config
	templates map[string]*template.Template
}

type page struct {
	Title, Section, CSRF, Notice, Error string
	User                                models.User
	Categories                          []models.Category
	Expenses                            []models.Expense
	Budgets                             []models.Budget
	Recurring                           []models.Recurring
	Form                                map[string]string
	Errors                              map[string]string
	Period, Today                       string
	Year, Count                         int
	Total                               int64
	EditID                              int64
}

type userKey struct{}

func user(r *http.Request) models.User {
	u, _ := r.Context().Value(userKey{}).(models.User)
	return u
}

func New(repo *repository.ExpenseRepository, cfg config.Config) (http.Handler, error) {
	s := &Server{repo: repo, config: cfg, templates: map[string]*template.Template{}}
	funcs := template.FuncMap{
		"money":        money,
		"decimal":      decimal,
		"categoryIcon": categoryIcon,
		"date": func(value string) string {
			if date, err := time.Parse(time.DateOnly, value); err == nil {
				return date.Format("02.01.2006")
			}
			return value
		},
		"id": func(n int64) string { return strconv.FormatInt(n, 10) },
		"percent": func(spent, limit int64) int64 {
			return min(100, int64(float64(spent)*100/float64(limit)))
		},
		"frequency": func(value string) string {
			if value == "weekly" {
				return "Еженедельно"
			}
			return "Ежемесячно"
		},
	}
	for _, name := range []string{"home", "about", "login", "register", "expenses", "edit", "stats", "planning", "404", "500", "403"} {
		t, err := template.New("layout.html").Funcs(funcs).ParseFS(web.Assets, "templates/layout.html", "templates/"+name+".html")
		if err != nil {
			return nil, err
		}
		s.templates[name] = t
	}
	static, err := fs.Sub(web.Assets, "static")
	if err != nil {
		return nil, err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /about", s.about)
	mux.HandleFunc("/ping", ping)
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(static))))
	mux.HandleFunc("GET /register", s.registerPage)
	mux.HandleFunc("POST /register", s.register)
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.login)

	mux.Handle("POST /logout", s.requireUser(s.logout))
	mux.Handle("GET /expenses", s.requireUser(s.expenses))
	mux.Handle("POST /expenses", s.requireUser(s.createExpense))
	mux.Handle("GET /expenses/{id}/edit", s.requireUser(s.editExpense))
	mux.Handle("POST /expenses/{id}/edit", s.requireUser(s.updateExpense))
	mux.Handle("POST /expenses/{id}/delete", s.requireUser(s.deleteExpense))
	mux.Handle("GET /expenses/export", s.requireUser(s.export))
	mux.Handle("GET /stats", s.requireUser(s.stats))
	mux.Handle("GET /api/stats/by-category", s.requireUser(s.byCategory))
	mux.Handle("GET /api/stats/by-month", s.requireUser(s.byMonth))
	mux.Handle("GET /planning", s.requireUser(s.planning))
	mux.Handle("POST /planning/budget", s.requireUser(s.setBudget))
	mux.Handle("POST /planning/budget/{id}/delete", s.requireUser(s.deleteBudget))
	mux.Handle("POST /planning/recurring", s.requireUser(s.createRecurring))
	mux.Handle("POST /planning/recurring/{id}/delete", s.requireUser(s.deleteRecurring))
	mux.HandleFunc("/", s.notFound)
	return logging(s.recovering(s.headers(s.csrf(mux)))), nil
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, name string, p page) {
	p.User = user(r)
	p.CSRF = csrfToken(r)
	var buf bytes.Buffer
	err := s.templates[name].ExecuteTemplate(&buf, "layout.html", p)
	if err != nil {
		if name == "500" {
			log.Printf("render 500: %v", err)
			http.Error(w, "Внутренняя ошибка сервера", http.StatusInternalServerError)
			return
		}
		s.failure(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	u, err := s.sessionUser(r)
	switch {
	case err == nil && u.ID != 0:
		http.Redirect(w, r, "/expenses", http.StatusSeeOther)
	case err != nil && !errors.Is(err, repository.ErrNotFound):
		s.failure(w, r, err)
	default:
		s.render(w, r, http.StatusOK, "home", page{Title: "Учёт личных трат"})
	}
}

func (s *Server) about(w http.ResponseWriter, r *http.Request) {
	u, err := s.sessionUser(r)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		s.failure(w, r, err)
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), userKey{}, u))
	s.render(w, r, http.StatusOK, "about", page{Title: "О проекте"})
}

func ping(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("pong"))
}

func (s *Server) now() time.Time {
	if s.config.Location == nil {
		return time.Now().UTC()
	}
	return time.Now().In(s.config.Location)
}

func (s *Server) materialize(w http.ResponseWriter, r *http.Request) bool {
	err := s.repo.MaterializeRecurring(r.Context(), user(r).ID, s.now().Format(time.DateOnly))
	if err != nil {
		s.failure(w, r, err)
	}
	return err == nil
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusNotFound, "404", page{Title: "Страница не найдена"})
}

func (s *Server) failure(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, repository.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	log.Printf("ошибка %s %s: %v", r.Method, r.URL.Path, err)
	if isAPI(r) {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Внутренняя ошибка сервера."})
		return
	}
	s.render(w, r, http.StatusInternalServerError, "500", page{Title: "Ошибка сервера"})
}

func isAPI(r *http.Request) bool { return strings.HasPrefix(r.URL.Path, "/api/stats/") }

func decimal(value int64) string { return fmt.Sprintf("%d.%02d", value/100, value%100) }

func money(value int64) string {
	whole, fraction := strconv.FormatInt(value/100, 10), value%100
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "\u202f" + whole[i:]
	}
	if fraction != 0 {
		whole += fmt.Sprintf(",%02d", fraction)
	}
	return whole + "\u00a0₽"
}

func categoryIcon(id int64) string {
	icons := [...]string{"▦", "⌑", "↗", "⌂", "✧", "✚", "◇", "☕", "≋"}
	if id < 1 || id >= int64(len(icons)) {
		return icons[0]
	}
	return icons[id]
}
