package ai

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientInfoIsRemembered(t *testing.T) {
	calls, status := 0, 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(status)
		io.WriteString(w, `{"version": "1", "models": [{"id": "a", "task": "embed", "installed": true}]}`)
	}))
	defer srv.Close()
	c := NewClient(srv.URL + "/")
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Info(gone); err == nil {
		t.Fatal("a request that was given up succeeded")
	}
	for range 3 {
		i, err := c.Info(context.Background())
		if err != nil {
			t.Fatal(err) // the one that was given up isn't remembered
		}
		if _, ok := i.Model(TaskEmbed, "a"); !ok || calls != 1 {
			t.Fatalf("info = %+v after %d calls", i, calls)
		}
	}
	// Its silence is remembered as well.
	status, calls = 500, 0
	c = NewClient(srv.URL)
	for range 3 {
		if _, err := c.Info(context.Background()); err == nil || calls != 1 {
			t.Fatalf("err = %v after %d calls", err, calls)
		}
	}
}

func TestClientErrors(t *testing.T) {
	answer, status := "", 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, answer)
	}))
	c, ctx := NewClient(srv.URL), context.Background()
	embed := func() error { _, _, err := c.EmbedText(ctx, "a", "secret words"); return err }

	answer, status = `{"error": {"code": "bad_picture", "message": "m"}}`, 422
	if err := embed(); !AboutPicture(err) {
		t.Fatalf("422 = %v", err)
	}
	answer, status = "<html>", 502
	var se *ServiceError
	if err := embed(); !errors.As(err, &se) || se.Code != "failed" || AboutPicture(err) {
		t.Fatalf("no JSON = %v", err)
	}
	for _, bad := range []string{"", "{}", `{"vector": "%%"}`, `{"vector": "AAA="}`} {
		if answer, status = bad, 200; embed() == nil {
			t.Fatalf("%q was taken for an answer", bad)
		}
	}
	srv.Close()
	if err := embed(); !errors.Is(err, ErrUnreachable) || strings.Contains(err.Error(), "secret") {
		t.Fatalf("service gone = %v", err)
	}
}
