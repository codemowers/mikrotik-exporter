package exporter

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-routeros/routeros/v3/proto"
)

func fakeRouter(t *testing.T, serve func(net.Conn)) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				serve(conn)
			}()
		}
	}()
	t.Cleanup(func() { _ = listener.Close(); <-done; wg.Wait() })
	return listener.Addr().String()
}
func writeSentence(w proto.Writer, words ...string) error {
	w.BeginSentence()
	for _, word := range words {
		w.WriteWord(word)
	}
	return w.EndSentence()
}
func probe(t *testing.T, handler http.Handler, target, user string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("GET", "/probe?target="+url.QueryEscape(target)+"&module=full", nil)
	req.SetBasicAuth(user, "password:with:colons")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}
func TestConcurrentProbes(t *testing.T) {
	// Both sessions must reach identity before either is allowed to continue.
	// This catches serialization, shared connections, and cross-target label leaks.
	ready := make(chan struct{}, 2)
	release := make(chan struct{})
	target := fakeRouter(t, func(conn net.Conn) {
		reader, writer := proto.NewReader(conn), proto.NewWriter(conn)
		identity := ""
		for {
			sentence, err := reader.ReadSentence()
			if err != nil {
				return
			}
			switch sentence.Word {
			case "/login":
				if sentence.Map["password"] != "password:with:colons" {
					t.Error("password was truncated")
				}
				identity = sentence.Map["name"]
			case "/system/identity/print":
				ready <- struct{}{}
				select {
				case <-release:
				case <-time.After(3 * time.Second):
					t.Error("concurrent probes serialized")
					return
				}
				if err := writeSentence(writer, "!re", "=name="+identity); err != nil {
					return
				}
			case "/system/routerboard/print":
				if err := writeSentence(writer, "!trap", "=message=no such command prefix"); err != nil {
					return
				}
			case "/system/resource/print":
				if err := writeSentence(writer, "!re", "=free-memory=1234", "=version=7.20"); err != nil {
					return
				}
			}
			if err := writeSentence(writer, "!done"); err != nil {
				return
			}
		}
	})
	handler, err := Handler("custom_", 4*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan struct {
		user string
		rec  *httptest.ResponseRecorder
	}, 2)
	for _, user := range []string{"router-a", "router-b"} {
		go func() {
			results <- struct {
				user string
				rec  *httptest.ResponseRecorder
			}{user, probe(t, handler, target, user)}
		}()
	}
	for range 2 {
		select {
		case <-ready:
		case <-time.After(4 * time.Second):
			t.Fatal("probes did not overlap")
		}
	}
	close(release)
	for range 2 {
		result := <-results
		body := result.rec.Body.String()
		if result.rec.Code != 200 {
			t.Fatalf("%d: %s", result.rec.Code, body)
		}
		expected := fmt.Sprintf("custom_system_free_memory_bytes{identity=%q} 1234", result.user)
		if !strings.Contains(body, expected) {
			t.Fatalf("missing %s in %s", expected, body)
		}
		other := "router-a"
		if result.user == other {
			other = "router-b"
		}
		if strings.Contains(body, other) {
			t.Fatal("another probe's labels leaked")
		}
		if strings.Contains(body, "go_gc_") {
			t.Fatal("global default registry leaked")
		}
		if !strings.Contains(result.rec.Header().Get("Content-Type"), "text/plain") {
			t.Fatal("missing exposition type")
		}
	}
}
func TestProbeValidation(t *testing.T) {
	handler, err := Handler("mikrotik_", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path   string
		auth   bool
		status int
	}{{"/probe?target=localhost", false, 400}, {"/probe", true, 400}, {"/probe?target=localhost:bad", true, 400}, {"/metrics", true, 404}} {
		req := httptest.NewRequest("GET", tc.path, nil)
		if tc.auth {
			req.SetBasicAuth("user", "pass")
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Errorf("%s: %d", tc.path, rec.Code)
		}
	}
	for _, prefix := range []string{"bad-prefix", "1bad_", "quote\""} {
		if _, err := Handler(prefix, time.Second); err == nil {
			t.Errorf("accepted %q", prefix)
		}
	}
}
func TestTargetAddress(t *testing.T) {
	for input, want := range map[string]string{"router": "router:8728", "192.0.2.1:9000": "192.0.2.1:9000", "2001:db8::1": "[2001:db8::1]:8728", "[2001:db8::1]": "[2001:db8::1]:8728", "[2001:db8::1]:9000": "[2001:db8::1]:9000"} {
		got, err := targetAddress(input)
		if err != nil || got != want {
			t.Errorf("%s: %s %v", input, got, err)
		}
	}
	for _, input := range []string{"", ":8728", "router:0", "router:65536", "http://router", "bad host", "[bad]"} {
		if _, err := targetAddress(input); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
}
func TestLoginFailure(t *testing.T) {
	target := fakeRouter(t, func(conn net.Conn) {
		r, w := proto.NewReader(conn), proto.NewWriter(conn)
		if _, err := r.ReadSentence(); err != nil {
			return
		}
		_ = writeSentence(w, "!trap", "=message=invalid user name or password")
		_ = writeSentence(w, "!done")
	})
	handler, _ := Handler("mikrotik_", time.Second)
	if rec := probe(t, handler, target, "user"); rec.Code != 403 {
		t.Fatalf("%d: %s", rec.Code, rec.Body.String())
	}
}
func TestProbeTimeoutAndCancellation(t *testing.T) {
	for _, cancelRequest := range []bool{false, true} {
		t.Run(fmt.Sprint(cancelRequest), func(t *testing.T) {
			login := make(chan struct{})
			closed := make(chan struct{})
			target := fakeRouter(t, func(conn net.Conn) {
				r := proto.NewReader(conn)
				if _, err := r.ReadSentence(); err != nil {
					return
				}
				close(login)
				_, _ = r.ReadSentence()
				close(closed)
			})
			handler, _ := Handler("mikrotik_", 5*time.Second)
			req := httptest.NewRequest("GET", "/probe?target="+url.QueryEscape(target), nil)
			req.SetBasicAuth("user", "pass")
			ctx, cancel := context.WithCancel(req.Context())
			defer cancel()
			req = req.WithContext(ctx)
			if !cancelRequest {
				req.Header.Set("X-Prometheus-Scrape-Timeout-Seconds", "0.1")
			}
			result := make(chan *httptest.ResponseRecorder, 1)
			go func() { rec := httptest.NewRecorder(); handler.ServeHTTP(rec, req); result <- rec }()
			<-login
			if cancelRequest {
				cancel()
			}
			select {
			case rec := <-result:
				if rec.Code != 503 {
					t.Fatalf("status %d", rec.Code)
				}
			case <-time.After(time.Second):
				t.Fatal("probe did not stop")
			}
			select {
			case <-closed:
			case <-time.After(time.Second):
				t.Fatal("RouterOS connection leaked")
			}
		})
	}
}

func TestCollectionTransportFailureRejectsPartialMetrics(t *testing.T) {
	for _, stall := range []bool{false, true} {
		t.Run(fmt.Sprint(stall), func(t *testing.T) {
			target := fakeRouter(t, func(conn net.Conn) {
				reader, writer := proto.NewReader(conn), proto.NewWriter(conn)
				for {
					sentence, err := reader.ReadSentence()
					if err != nil {
						return
					}
					switch sentence.Word {
					case "/system/identity/print":
						_ = writeSentence(writer, "!re", "=name=router")
					case "/system/routerboard/print":
						_ = writeSentence(writer, "!re", "=model=test")
					case "/system/resource/print":
						if stall {
							_, _ = reader.ReadSentence()
						}
						return
					}
					if err := writeSentence(writer, "!done"); err != nil {
						return
					}
				}
			})
			handler, _ := Handler("mikrotik_", 100*time.Millisecond)
			rec := probe(t, handler, target, "user")
			if rec.Code != 500 {
				t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), "mikrotik_system_hardware_info{") {
				t.Fatal("partial metrics were returned")
			}
		})
	}
}
