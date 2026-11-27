package handlers

import (
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"uchet-trat/internal/models"
	"uchet-trat/internal/repository"
)

// A fixed bcrypt hash keeps work comparable for existing and unknown emails.
const dummyHash = "$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy"

func authPage(title, section string) page {
	return page{Title: title, Section: section, Form: map[string]string{}, Errors: map[string]string{}}
}

func (s *Server) showAuth(w http.ResponseWriter, r *http.Request, name string, p page) {
	_, err := s.sessionUser(r)
	if err == nil {
		http.Redirect(w, r, "/expenses", http.StatusSeeOther)
		return
	}
	if !errors.Is(err, repository.ErrNotFound) {
		s.failure(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, name, p)
}

func (s *Server) registerPage(w http.ResponseWriter, r *http.Request) {
	s.showAuth(w, r, "register", authPage("Регистрация", "register"))
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	p := authPage("Вход", "login")
	if r.URL.Query().Get("registered") == "1" {
		p.Notice = "Аккаунт создан. Войдите с вашим паролем."
	}
	s.showAuth(w, r, "login", p)
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	p := authPage("Регистрация", "register")
	email := strings.ToLower(strings.TrimSpace(r.PostForm.Get("email")))
	password := r.PostForm.Get("password")
	p.Form["email"] = email
	address, err := mail.ParseAddress(email)
	if len(email) > 254 || err != nil || address.Address != email || !strings.Contains(email, ".") {
		p.Errors["email"] = "Введите корректную электронную почту."
	}
	if utf8.RuneCountInString(password) < 8 || len(password) > 72 || strings.ContainsRune(password, 0) {
		p.Errors["password"] = "Используйте минимум 8 символов и максимум 72 байта."
	}
	if password != r.PostForm.Get("confirm") {
		p.Errors["confirm"] = "Пароли должны совпадать."
	}
	if len(p.Errors) != 0 {
		s.render(w, r, http.StatusUnprocessableEntity, "register", p)
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		s.failure(w, r, err)
		return
	}
	created, err := s.repo.CreateUser(r.Context(), email, hash)
	if err != nil {
		s.failure(w, r, err)
		return
	}
	if !created {
		p.Errors["email"] = "Аккаунт с этой почтой уже существует."
		s.render(w, r, http.StatusUnprocessableEntity, "register", p)
		return
	}
	http.Redirect(w, r, "/login?registered=1", http.StatusSeeOther)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	p := authPage("Вход", "login")
	email := strings.ToLower(strings.TrimSpace(r.PostForm.Get("email")))
	password := r.PostForm.Get("password")
	p.Form["email"] = email
	if email == "" || password == "" || len(email) > 254 || len(password) > 72 {
		p.Error = "Введите почту и пароль."
		s.render(w, r, http.StatusUnprocessableEntity, "login", p)
		return
	}
	u, err := s.repo.FindUser(r.Context(), email)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		s.failure(w, r, err)
		return
	}
	hash := u.PasswordHash
	if u.ID == 0 {
		hash = []byte(dummyHash)
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil || u.ID == 0 {
		p.Error = "Почта или пароль указаны неверно."
		s.render(w, r, http.StatusUnauthorized, "login", p)
		return
	}
	if err := s.removeSession(r); err != nil {
		s.failure(w, r, err)
		return
	}
	token := randomToken()
	now := s.now()
	err = s.repo.CreateSession(r.Context(), s.signature("session", token), u.ID, now.Add(sessionLifetime).Unix(), now.Unix())
	if err != nil {
		s.failure(w, r, err)
		return
	}
	s.cookie(w, sessionCookie, token, int(sessionLifetime.Seconds()))
	http.Redirect(w, r, "/expenses", http.StatusSeeOther)
}

func (s *Server) sessionUser(r *http.Request) (models.User, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || len(c.Value) != 43 {
		return models.User{}, repository.ErrNotFound
	}
	return s.repo.SessionUser(r.Context(), s.signature("session", c.Value), s.now().Unix())
}

func (s *Server) removeSession(r *http.Request) error {
	c, err := r.Cookie(sessionCookie)
	if err != nil || len(c.Value) != 43 {
		return nil
	}
	return s.repo.DeleteSession(r.Context(), s.signature("session", c.Value))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if err := s.removeSession(r); err != nil {
		s.failure(w, r, err)
		return
	}
	s.cookie(w, sessionCookie, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
