package gateway

import (
	"context"
	"io"
	"log"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type testHandler struct {
	active    int32
	maxActive int32
	calls     int32
}

func (h *testHandler) Handle(ctx context.Context, satelliteID, area string, pcm []byte) ([]byte, error) {
	n := atomic.AddInt32(&h.active, 1)
	for {
		old := atomic.LoadInt32(&h.maxActive)
		if n <= old || atomic.CompareAndSwapInt32(&h.maxActive, old, n) {
			break
		}
	}
	atomic.AddInt32(&h.calls, 1)
	time.Sleep(15 * time.Millisecond)
	atomic.AddInt32(&h.active, -1)
	out := []byte{byte(len(pcm))}
	out = append(out, pcm...)
	return out, nil
}

func newTestServer(t *testing.T, maxBytes int, h Handler) *httptest.Server {
	t.Helper()
	srv, err := New(Config{
		MaxAudioBytes: maxBytes,
		Satellites:    []Satellite{{ID: "salon", Area: "Sala"}},
	}, h, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return httptest.NewServer(srv.Handler())
}

func wsURL(httpURL, query string) string {
	return "ws" + strings.TrimPrefix(httpURL, "http") + "/ws" + query
}

func TestUnknownSatelliteRejected(t *testing.T) {
	srv := newTestServer(t, 100, &testHandler{})
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, _, err := websocket.Dial(ctx, wsURL(srv.URL, "?satellite=unknown"), nil); err == nil {
		t.Fatal("Dial succeeded for unknown satellite")
	}
}

func TestInvalidPayloadRejected(t *testing.T) {
	tests := []struct {
		name string
		run  func(conn *websocket.Conn) error
	}{
		{"empty", func(conn *websocket.Conn) error {
			return conn.Write(context.Background(), websocket.MessageBinary, []byte{})
		}},
		{"odd", func(conn *websocket.Conn) error {
			return conn.Write(context.Background(), websocket.MessageBinary, []byte{1, 2, 3})
		}},
		{"too large", func(conn *websocket.Conn) error {
			return conn.Write(context.Background(), websocket.MessageBinary, make([]byte, 102))
		}},
		{"text message", func(conn *websocket.Conn) error {
			return conn.Write(context.Background(), websocket.MessageText, []byte("hola"))
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := &testHandler{}
			srv := newTestServer(t, 100, h)
			defer srv.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			conn, _, err := websocket.Dial(ctx, wsURL(srv.URL, "?satellite=salon"), nil)
			if err != nil {
				t.Fatalf("Dial: %v", err)
			}
			defer conn.Close(websocket.StatusNormalClosure, "")
			if err := tc.run(conn); err != nil {
				t.Fatalf("Write: %v", err)
			}
			if _, _, err := conn.Read(ctx); err == nil {
				t.Fatal("connection stayed open after invalid payload")
			}
			if atomic.LoadInt32(&h.calls) != 0 {
				t.Error("handler called for invalid payload")
			}
		})
	}
}

func TestPayloadLargerThanDefaultReadLimitAccepted(t *testing.T) {
	h := &testHandler{}
	srv := newTestServer(t, 128*1024, h)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, wsURL(srv.URL, "?satellite=salon"), nil)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
	conn.SetReadLimit(256 * 1024)

	payload := make([]byte, 64*1024)
	if err := conn.Write(ctx, websocket.MessageBinary, payload); err != nil {
		t.Fatalf("Write: %v", err)
	}
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(data) != len(payload)+1 {
		t.Errorf("response length = %d, want %d", len(data), len(payload)+1)
	}
	if atomic.LoadInt32(&h.calls) != 1 {
		t.Errorf("handler calls = %d, want 1", atomic.LoadInt32(&h.calls))
	}
}

func TestSequentialCommands(t *testing.T) {
	h := &testHandler{}
	srv := newTestServer(t, 100, h)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, wsURL(srv.URL, "?satellite=salon"), nil)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")

	if err := conn.Write(ctx, websocket.MessageBinary, []byte{1, 2}); err != nil {
		t.Fatalf("Write 1: %v", err)
	}
	if err := conn.Write(ctx, websocket.MessageBinary, []byte{3, 4, 5, 6}); err != nil {
		t.Fatalf("Write 2: %v", err)
	}
	for i, want := range [][]byte{{2, 1, 2}, {4, 3, 4, 5, 6}} {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("Read %d: %v", i+1, err)
		}
		if typ != websocket.MessageBinary {
			t.Errorf("response %d type = %v, want binary", i+1, typ)
		}
		if string(data) != string(want) {
			t.Errorf("response %d = %v, want %v", i+1, data, want)
		}
	}
	if got := atomic.LoadInt32(&h.maxActive); got != 1 {
		t.Errorf("max concurrent commands = %d, want 1", got)
	}
	if atomic.LoadInt32(&h.calls) != 2 {
		t.Errorf("handler calls = %d, want 2", atomic.LoadInt32(&h.calls))
	}
}
