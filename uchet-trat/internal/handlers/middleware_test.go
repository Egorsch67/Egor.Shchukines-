package handlers

import (
	"html/template"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecoveryAndLogging(t *testing.T) {
	server := &Server{templates: map[string]*template.Template{
		"500": template.Must(template.New("layout.html").Parse("{{.Title}}")),
	}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /panic", func(http.ResponseWriter, *http.Request) { panic("test panic") })
	mux.HandleFunc("/ping", ping)
	var logs strings.Builder
	previous := log.Writer()
	t.Cleanup(func() { log.SetOutput(previous) })
	log.SetOutput(&logs)
	handler := logging(server.recovering(mux))

	broken := httptest.NewRecorder()
	handler.ServeHTTP(broken, httptest.NewRequest(http.MethodGet, "/panic", nil))
	if broken.Code != 500 || broken.Body.String() != "Ошибка сервера" {
		t.Fatalf("panic response: %d %q", broken.Code, broken.Body)
	}
	next := httptest.NewRecorder()
	handler.ServeHTTP(next, httptest.NewRequest(http.MethodGet, "/ping", nil))
	if next.Code != 200 || next.Body.String() != "pong" {
		t.Fatalf("following response: %d %q", next.Code, next.Body)
	}
	for _, line := range []string{`method=GET path="/panic" status=500 duration=`, `method=GET path="/ping" status=200 duration=`} {
		if !strings.Contains(logs.String(), line) {
			t.Fatalf("missing log %q", line)
		}
	}
	t.Logf("\n%s", logs.String())
}
