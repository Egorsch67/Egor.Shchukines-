package app_test

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"uchet-trat/internal/app"
	"uchet-trat/internal/config"
	"uchet-trat/internal/models"
)

const testPassword = "test-password-2026"

func TestUserWorkflow(t *testing.T) {
	cfg := config.Config{
		DBPath:        filepath.Join(t.TempDir(), "test.db"),
		SessionSecret: []byte("test-only-key-at-least-thirty-two-bytes"),
		Location:      time.UTC,
	}
	listener := newServer(t, cfg)
	defer listener.close()
	guest := newClient(t)
	owner := newClient(t)
	other := newClient(t)

	expect(t, guest.get(t, listener.url, "/"), 200, "Учёт личных трат")
	expect(t, guest.get(t, listener.url, "/about"), 200, "Возможности")
	ping := guest.get(t, listener.url, "/ping")
	if ping.text != "pong" || !strings.HasPrefix(ping.headers.Get("Content-Type"), "text/plain") {
		t.Fatalf("ping = %q, headers=%v", ping.text, ping.headers)
	}
	wrongMethod := guest.request(t, listener.url, http.MethodHead, "/ping", nil)
	if wrongMethod.status != 405 || wrongMethod.headers.Get("Allow") != "GET" {
		t.Fatalf("HEAD ping = %d, headers=%v", wrongMethod.status, wrongMethod.headers)
	}
	expect(t, guest.request(t, listener.url, http.MethodPost, "/ping", nil), 405, "")
	expect(t, guest.get(t, listener.url, "/missing"), 404, "Страница не найдена")
	redirect(t, guest.get(t, listener.url, "/expenses"), "/login")
	expect(t, guest.get(t, listener.url, "/api/stats/by-month"), 401, "Войдите в аккаунт")
	expect(t, guest.request(t, listener.url, http.MethodPost, "/register", url.Values{}), 403, "Недействительная форма")

	owner.signup(t, listener.url, "owner@example.test")
	other.signup(t, listener.url, "other@example.test")
	badLogin := newClient(t)
	badLogin.load(t, listener.url, "/login")
	expect(t, badLogin.post(t, listener.url, "/login", url.Values{
		"email": {"owner@example.test"}, "password": {"wrong-password"},
	}), 401, "Почта или пароль")
	expect(t, owner.get(t, listener.url, "/expenses"), 200, "Журнал пока пуст")
	expect(t, owner.get(t, listener.url, "/api/stats/by-category"), 200, "[]")
	invalid := expense("-2", "Остаётся в форме", "2026-06-12", "1")
	expect(t, owner.post(t, listener.url, "/expenses", invalid), 422, "Остаётся в форме", "Введите сумму")
	expect(t, owner.post(t, listener.url, "/expenses", expense("1.20", "", "2026-02-30", "90")), 422, "Выберите категорию", "Укажите дату", "Введите описание")

	redirect(t, owner.post(t, listener.url, "/expenses", expense("450,20", "Овощи", "2026-06-12", "1")), "/expenses?notice=added")
	redirect(t, owner.post(t, listener.url, "/expenses", expense("78", "Метро", "2026-06-13", "2")), "/expenses?notice=added")
	redirect(t, owner.post(t, listener.url, "/expenses", expense("10.01", "=SUM(2+2)", "2026-06-14", "1")), "/expenses?notice=added")
	redirect(t, owner.post(t, listener.url, "/expenses", expense("5", "<em>Экранировано</em>", "2026-06-14", "1")), "/expenses?notice=added")
	redirect(t, other.post(t, listener.url, "/expenses", expense("999", "Трата второго аккаунта", "2026-06-12", "1")), "/expenses?notice=added")

	all := owner.get(t, listener.url, "/expenses")
	expect(t, all, 200, "Овощи", "Метро", "&lt;em&gt;Экранировано&lt;/em&gt;")
	absent(t, all, "<em>Экранировано</em>", "Трата второго аккаунта")
	expect(t, other.get(t, listener.url, "/expenses"), 200, "Трата второго аккаунта")
	absent(t, other.get(t, listener.url, "/expenses"), "Овощи", "Метро")
	for _, query := range []string{"category=2", "from=2026-06-13&to=2026-06-13", "category=2&from=2026-06-13&to=2026-06-13"} {
		filtered := owner.get(t, listener.url, "/expenses?"+query)
		expect(t, filtered, 200, "Метро")
		absent(t, filtered, "Овощи", "Экранировано")
	}
	absent(t, owner.get(t, listener.url, "/expenses?from=2026-06-13"), "Овощи")
	absent(t, owner.get(t, listener.url, "/expenses?to=2026-06-12"), "Метро")
	expect(t, owner.get(t, listener.url, "/expenses?from=2026-06-14&to=2026-06-13"), 400, "Дата начала")

	expect(t, owner.get(t, listener.url, "/expenses/1/edit"), 200, "Овощи")
	expect(t, other.get(t, listener.url, "/expenses/1/edit"), 404, "Страница не найдена")
	expect(t, other.post(t, listener.url, "/expenses/1/edit", expense("1", "Чужая", "2026-06-12", "1")), 404, "")
	expect(t, other.post(t, listener.url, "/expenses/1/delete", nil), 404, "")
	expect(t, owner.post(t, listener.url, "/expenses/1/edit", expense("0", "Сохранённый ввод", "2026-06-12", "1")), 422, "Сохранённый ввод", "Введите сумму")
	redirect(t, owner.post(t, listener.url, "/expenses/1/edit", expense("451", "Овощи и фрукты", "2026-06-12", "1")), "/expenses?notice=edited")
	redirect(t, owner.post(t, listener.url, "/expenses/2/delete", nil), "/expenses?notice=deleted")
	absent(t, owner.get(t, listener.url, "/expenses"), "Метро")

	byCategory := owner.get(t, listener.url, "/api/stats/by-category?from=2026-06-01&to=2026-06-30")
	categories := totals(t, byCategory)
	if len(categories) != 1 || categories[0].Label != "Продукты" || categories[0].Amount != 46601 {
		t.Fatalf("category totals: %+v", categories)
	}
	byMonth := totals(t, owner.get(t, listener.url, "/api/stats/by-month?year=2026"))
	if len(byMonth) != 12 || byMonth[0].Amount != 0 || byMonth[5].Amount != 46601 {
		t.Fatalf("month totals: %+v", byMonth)
	}
	expect(t, owner.get(t, listener.url, "/api/stats/by-month?year=abcd"), 400, "Введите год")

	export := owner.get(t, listener.url, "/expenses/export")
	if !strings.HasPrefix(export.headers.Get("Content-Type"), "text/csv") ||
		!strings.HasPrefix(export.headers.Get("Content-Disposition"), "attachment; filename=\"expenses-") {
		t.Fatalf("export headers: %v", export.headers)
	}
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(export.text, "\ufeff"))).ReadAll()
	if err != nil || len(records) != 4 || records[2][2] != "'=SUM(2+2)" {
		t.Fatalf("export rows=%v, error=%v", records, err)
	}
	absent(t, export, "Трата второго аккаунта", "Метро")

	db, err := sql.Open("sqlite", cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var hash []byte
	err = db.QueryRow("SELECT password_hash FROM users WHERE email=?", "owner@example.test").Scan(&hash)
	if err != nil || string(hash) == testPassword || bcrypt.CompareHashAndPassword(hash, []byte(testPassword)) != nil {
		t.Fatal("password is not stored as a valid bcrypt hash")
	}

	listener.close()
	reopened := newServer(t, cfg)
	defer reopened.close()
	expect(t, owner.get(t, reopened.url, "/expenses"), 200, "Овощи и фрукты")
	redirect(t, owner.post(t, reopened.url, "/logout", nil), "/login")
	redirect(t, owner.get(t, reopened.url, "/expenses"), "/login")
	if _, err := db.Exec("UPDATE sessions SET expires_at=0"); err != nil {
		t.Fatal(err)
	}
	redirect(t, other.get(t, reopened.url, "/expenses"), "/login")
}

func TestPlanning(t *testing.T) {
	cfg := config.Config{DBPath: filepath.Join(t.TempDir(), "planning.db"), SessionSecret: []byte("test-only-key-at-least-thirty-two-bytes")}
	server := newServer(t, cfg)
	defer server.close()
	client := newClient(t)
	client.signup(t, server.url, "planner@example.test")
	other := newClient(t)
	other.signup(t, server.url, "private@example.test")
	today := time.Now().UTC().Format(time.DateOnly)

	redirect(t, client.post(t, server.url, "/planning/budget", url.Values{"category": {"2"}, "amount": {"100"}}), "/planning?notice=limit")
	rule := expense("120", "Проездной", today, "2")
	rule.Set("frequency", "monthly")
	redirect(t, client.post(t, server.url, "/planning/recurring", rule), "/planning?notice=scheduled")
	for i := 0; i < 2; i++ {
		response := client.get(t, server.url, "/expenses")
		expect(t, response, 200, "Лимит за текущий месяц превышен", "Проездной")
		if strings.Count(response.text, "<strong>Проездной</strong>") != 1 {
			t.Fatal("recurring expense was duplicated")
		}
	}
	absent(t, other.get(t, server.url, "/planning"), "Проездной")
	expect(t, other.post(t, server.url, "/planning/recurring/1/delete", nil), 404, "")
	expect(t, other.post(t, server.url, "/planning/budget/2/delete", nil), 404, "")
	redirect(t, client.post(t, server.url, "/planning/recurring/1/delete", nil), "/planning?notice=stopped")
	expect(t, client.get(t, server.url, "/expenses"), 200, "Проездной")
	redirect(t, client.post(t, server.url, "/planning/budget/2/delete", nil), "/planning?notice=removed")
	absent(t, client.get(t, server.url, "/expenses"), "Лимит за текущий месяц превышен")
}

type server struct {
	url   string
	close func()
}

func newServer(t *testing.T, cfg config.Config) server {
	t.Helper()
	handler, closeDB, err := app.Open(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(handler)
	return server{httpServer.URL, func() { httpServer.Close(); _ = closeDB() }}
}

type client struct {
	http.Client
	csrf string
}

type response struct {
	status  int
	headers http.Header
	text    string
}

var csrfField = regexp.MustCompile(`name="_csrf" value="([^"]+)"`)

func newClient(t *testing.T) *client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &client{Client: http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}}
}

func (c *client) request(t *testing.T, base, method, path string, values url.Values) response {
	t.Helper()
	var body io.Reader
	if values != nil {
		body = strings.NewReader(values.Encode())
	}
	request, err := http.NewRequest(method, base+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if values != nil {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	res, err := c.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(bufio.NewReader(res.Body))
	if err != nil {
		t.Fatal(err)
	}
	return response{res.StatusCode, res.Header, string(data)}
}

func (c *client) get(t *testing.T, base, path string) response {
	t.Helper()
	return c.request(t, base, http.MethodGet, path, nil)
}

func (c *client) load(t *testing.T, base, path string) {
	t.Helper()
	res := c.get(t, base, path)
	expect(t, res, 200, "")
	match := csrfField.FindStringSubmatch(res.text)
	if len(match) != 2 {
		t.Fatal("missing CSRF field")
	}
	c.csrf = match[1]
}

func (c *client) post(t *testing.T, base, path string, values url.Values) response {
	t.Helper()
	if values == nil {
		values = url.Values{}
	}
	values.Set("_csrf", c.csrf)
	return c.request(t, base, http.MethodPost, path, values)
}

func (c *client) signup(t *testing.T, base, email string) {
	t.Helper()
	c.load(t, base, "/register")
	redirect(t, c.post(t, base, "/register", url.Values{
		"email": {email}, "password": {testPassword}, "confirm": {testPassword},
	}), "/login?registered=1")
	c.load(t, base, "/login?registered=1")
	redirect(t, c.post(t, base, "/login", url.Values{"email": {email}, "password": {testPassword}}), "/expenses")
}

func expense(amount, desc, date, category string) url.Values {
	return url.Values{"amount": {amount}, "description": {desc}, "date": {date}, "category": {category}}
}

func expect(t *testing.T, res response, code int, substrings ...string) {
	t.Helper()
	if res.status != code {
		t.Fatalf("status %d, want %d; location=%q", res.status, code, res.headers.Get("Location"))
	}
	for _, text := range substrings {
		if !strings.Contains(res.text, text) {
			t.Fatalf("response does not contain %q", text)
		}
	}
}

func absent(t *testing.T, res response, substrings ...string) {
	t.Helper()
	for _, text := range substrings {
		if strings.Contains(res.text, text) {
			t.Fatalf("response contains %q", text)
		}
	}
}

func redirect(t *testing.T, res response, location string) {
	t.Helper()
	expect(t, res, 303)
	if actual := res.headers.Get("Location"); actual != location {
		t.Fatalf("redirect to %q, want %q", actual, location)
	}
}

func totals(t *testing.T, res response) []models.Total {
	t.Helper()
	expect(t, res, 200)
	if !strings.HasPrefix(res.headers.Get("Content-Type"), "application/json") {
		t.Fatalf("unexpected JSON response headers: %v", res.headers)
	}
	var result []models.Total
	if err := json.Unmarshal([]byte(res.text), &result); err != nil {
		t.Fatal(err)
	}
	return result
}
