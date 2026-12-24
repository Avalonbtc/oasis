package stream

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSSEHubPublishAndReceive(t *testing.T) {
	hub := NewHub()
	srv := httptest.NewServer(hub)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	sc := bufio.NewScanner(resp.Body)
	// Expect initial ready event.
	var readySeen bool
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "event: ready") {
			readySeen = true
			break
		}
	}
	if !readySeen {
		t.Fatal("expected ready SSE event")
	}

	hub.Publish("machine.status", map[string]any{"online": false})

	var statusSeen bool
	for sc.Scan() {
		if strings.Contains(sc.Text(), `"online":false`) {
			statusSeen = true
			break
		}
	}
	if !statusSeen {
		t.Fatal("expected published machine.status SSE payload")
	}
}

func TestSSEHubPublishToUserIsolation(t *testing.T) {
	hub := NewHub()
	userASrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.ServeHTTPForUser(w, r, "user-a")
	}))
	defer userASrv.Close()
	userBSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.ServeHTTPForUser(w, r, "user-b")
	}))
	defer userBSrv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	reqA, _ := http.NewRequestWithContext(ctx, http.MethodGet, userASrv.URL, nil)
	respA, err := http.DefaultClient.Do(reqA)
	if err != nil {
		t.Fatal(err)
	}
	defer respA.Body.Close()
	reqB, _ := http.NewRequestWithContext(ctx, http.MethodGet, userBSrv.URL, nil)
	respB, err := http.DefaultClient.Do(reqB)
	if err != nil {
		t.Fatal(err)
	}
	defer respB.Body.Close()

	scA := bufio.NewScanner(respA.Body)
	scB := bufio.NewScanner(respB.Body)
	for scA.Scan() {
		if strings.HasPrefix(scA.Text(), "event: ready") {
			break
		}
	}
	for scB.Scan() {
		if strings.HasPrefix(scB.Text(), "event: ready") {
			break
		}
	}

	hub.PublishToUser("user-a", "alert.push", map[string]string{"secret": "for-a-only"})
	hub.PublishToUser("user-b", "alert.push", map[string]string{"secret": "for-b-only"})

	gotA := false
	for scA.Scan() {
		line := scA.Text()
		if strings.Contains(line, "for-b-only") {
			t.Fatalf("user-a leaked user-b alert: %q", line)
		}
		if strings.Contains(line, "for-a-only") {
			gotA = true
			break
		}
	}
	if !gotA {
		t.Fatal("user-a did not receive its own alert")
	}

	gotB := false
	for scB.Scan() {
		line := scB.Text()
		if strings.Contains(line, "for-a-only") {
			t.Fatalf("user-b leaked user-a alert: %q", line)
		}
		if strings.Contains(line, "for-b-only") {
			gotB = true
			break
		}
	}
	if !gotB {
		t.Fatal("user-b did not receive its own alert")
	}
}
