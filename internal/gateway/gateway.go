// Package gateway exposes the satellite WebSocket endpoint. It receives one
// complete PCM audio command per binary message and returns one binary audio
// message with the response.
package gateway

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Handler processes one command and returns response audio.
type Handler interface {
	Handle(ctx context.Context, satelliteID, area string, pcm []byte) ([]byte, error)
}

// Satellite maps a satellite identifier to its Home Assistant area name.
type Satellite struct {
	ID   string
	Area string
}

// Config holds the gateway settings.
type Config struct {
	Listen        string
	MaxAudioBytes int
	Satellites    []Satellite
}

// Server is the satellite gateway.
type Server struct {
	cfg      Config
	handler  Handler
	logger   *log.Logger
	byID     map[string]Satellite
	queueLen int
}

// New creates a gateway server.
func New(cfg Config, handler Handler, logger *log.Logger) (*Server, error) {
	byID := make(map[string]Satellite, len(cfg.Satellites))
	for _, s := range cfg.Satellites {
		if s.ID == "" || s.Area == "" {
			return nil, fmt.Errorf("gateway: satellite id and area are required")
		}
		if _, dup := byID[s.ID]; dup {
			return nil, fmt.Errorf("gateway: duplicate satellite %q", s.ID)
		}
		byID[s.ID] = s
	}
	if cfg.MaxAudioBytes <= 0 {
		return nil, fmt.Errorf("gateway: max audio bytes must be greater than zero")
	}
	if logger == nil {
		logger = log.Default()
	}
	return &Server{
		cfg:      cfg,
		handler:  handler,
		logger:   logger,
		byID:     byID,
		queueLen: 8,
	}, nil
}

// Handler returns the HTTP handler for tests and servers.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", s.handleWS)
	return mux
}

// Run listens on the configured address and serves until ctx is done.
func (s *Server) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.Listen)
	if err != nil {
		return fmt.Errorf("gateway listen %s: %w", s.cfg.Listen, err)
	}
	httpServer := &http.Server{Handler: s.Handler()}
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- httpServer.Serve(ln)
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
		err := <-serveErr
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("satellite")
	sat, ok := s.byID[id]
	if !ok {
		s.logger.Printf("gateway: unknown satellite %q", id)
		http.Error(w, "unknown satellite", http.StatusNotFound)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		s.logger.Printf("gateway: satellite %s: accept websocket: %v", id, err)
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
	conn.SetReadLimit(int64(s.cfg.MaxAudioBytes))

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	queue := make(chan []byte, s.queueLen)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		s.commandWorker(ctx, conn, sat, queue)
	}()

	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			break
		}
		if typ != websocket.MessageBinary {
			s.logger.Printf("gateway: satellite %s: rejected non-binary message", id)
			_ = conn.Close(websocket.StatusPolicyViolation, "binary audio message required")
			break
		}
		if err := s.validatePayload(data); err != nil {
			s.logger.Printf("gateway: satellite %s: rejected audio payload: %v", id, err)
			_ = conn.Close(websocket.StatusPolicyViolation, "invalid audio payload")
			break
		}
		select {
		case queue <- data:
		case <-ctx.Done():
			break
		}
		if ctx.Err() != nil {
			break
		}
	}
	cancel()
	close(queue)
	wg.Wait()
}

func (s *Server) validatePayload(data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("empty payload")
	}
	if len(data)%2 != 0 {
		return fmt.Errorf("odd byte length %d", len(data))
	}
	if len(data) > s.cfg.MaxAudioBytes {
		return fmt.Errorf("payload of %d bytes exceeds maximum %d", len(data), s.cfg.MaxAudioBytes)
	}
	return nil
}

func (s *Server) commandWorker(ctx context.Context, conn *websocket.Conn, sat Satellite, queue <-chan []byte) {
	for pcm := range queue {
		if ctx.Err() != nil {
			return
		}
		audio, err := s.handler.Handle(ctx, sat.ID, sat.Area, pcm)
		if err != nil {
			s.logger.Printf("gateway: satellite %s: command failed: %v", sat.ID, err)
			_ = conn.Close(websocket.StatusInternalError, "command failed")
			return
		}
		if err := conn.Write(ctx, websocket.MessageBinary, audio); err != nil {
			s.logger.Printf("gateway: satellite %s: write response: %v", sat.ID, err)
			return
		}
	}
}
