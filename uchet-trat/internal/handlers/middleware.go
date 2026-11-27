package handlers

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"uchet-trat/internal/repository"
)

type requestLog struct {
	http.ResponseWriter
	status int
}

func (w *requestLog) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
		w.ResponseWriter.WriteHeader(status)
	}
}

func (w *requestLog) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &requestLog{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		status := rec.status
		if status == 0 {
			status = http.StatusOK
		}
		log.Printf("method=%s path=%q status=%d duration=%s", r.Method, r.URL.EscapedPath(), status, time.Since(start).Round(time.Microsecond))
	})
}

func (s *Server) recovering(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if failed := recover(); failed != nil {
				log.Printf("panic %s %s: %v\n%s", r.Method, r.URL.Path, failed, debug.Stack())
				if rec, ok := w.(*requestLog); ok && rec.status != 0 {
					return
				}
				if isAPI(r) {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Внутренняя ошибка сервера."})
					return
				}
				s.render(w, r, http.StatusInternalServerError, "500", page{Title: "Ошибка сервера"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' https://cdn.jsdelivr.net; style-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'")
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

const sessionCookie = "ut_session"
const csrfCookie = "ut_csrf"
const sessionLifetime = 7 * 24 * time.Hour

type csrfKey struct{}

func csrfToken(r *http.Request) string {
	token, _ := r.Context().Value(csrfKey{}).(string)
	return token
}

func randomToken() string {
	token := make([]byte, 32)
	rand.Read(token)
	return base64.RawURLEncoding.EncodeToString(token)
}

func (s *Server) signature(purpose, token string) string {
	mac := hmac.New(sha256.New, s.config.SessionSecret)
	_, _ = mac.Write([]byte(purpose + ":" + token))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *Server) cookie(w http.ResponseWriter, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", HttpOnly: true,
		Secure: s.config.SecureCookie, SameSite: http.SameSiteLaxMode, MaxAge: age,
	})
}

func (s *Server) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ping" || isAPI(r) || strings.HasPrefix(r.URL.Path, "/static/") {
			next.ServeHTTP(w, r)
			return
		}
		token := ""
		if c, err := r.Cookie(csrfCookie); err == nil {
			nonce, sig, ok := strings.Cut(c.Value, ".")
			if ok && len(nonce) == 43 && hmac.Equal([]byte(sig), []byte(s.signature("csrf", nonce))) {
				token = c.Value
			}
		}
		if r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
			if err := r.ParseForm(); err != nil {
				var limit *http.MaxBytesError
				if errors.As(err, &limit) {
					http.Error(w, "Форма слишком большая.", http.StatusRequestEntityTooLarge)
				} else {
					http.Error(w, "Некорректные данные формы.", http.StatusBadRequest)
				}
				return
			}
			if token == "" || strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") ||
				!hmac.Equal([]byte(token), []byte(r.PostForm.Get("_csrf"))) {
				s.render(w, r, http.StatusForbidden, "403", page{Title: "Недействительная форма"})
				return
			}
		} else if token == "" {
			nonce := randomToken()
			token = nonce + "." + s.signature("csrf", nonce)
			s.cookie(w, csrfCookie, token, 0)
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), csrfKey{}, token)))
	})
}

func (s *Server) requireUser(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, err := s.sessionUser(r)
		if errors.Is(err, repository.ErrNotFound) {
			if isAPI(r) {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Войдите в аккаунт."})
			} else {
				http.Redirect(w, r, "/login", http.StatusSeeOther)
			}
			return
		}
		if err != nil {
			s.failure(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, u)))
	})
}
