// Command demo-client is a software satellite for the demo. Space toggles
// microphone recording: the first press records with arecord into memory, the
// second press sends the PCM to the server and plays the response with aplay.
// q or Ctrl+C exits. Audio is never written to disk or logged.
package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/coder/websocket"
)

const (
	defaultWSURL          = "ws://127.0.0.1:8080/ws?satellite=salon"
	defaultMaxSeconds     = 30
	defaultConnectTimeout = 5 * time.Minute
	defaultReplyTimeout   = 120 * time.Second
)

var (
	micDevice string
	spkDevice string
	activeMu  sync.Mutex
	activeRec *recording
)

func main() {
	wsURL := envOr("DEMO_SERVER_WS", defaultWSURL)
	if v := strings.TrimSpace(os.Getenv("DEMO_SATELLITE_WS")); v != "" {
		wsURL = v
	}
	micDevice = os.Getenv("DEMO_MIC_DEVICE")
	spkDevice = os.Getenv("DEMO_SPEAKER_DEVICE")
	maxSeconds := envSeconds("DEMO_MAX_SECONDS", defaultMaxSeconds)
	connectTimeout := envDuration("DEMO_CONNECT_TIMEOUT", defaultConnectTimeout)
	replyTimeout := envDuration("DEMO_RESPONSE_TIMEOUT", defaultReplyTimeout)

	for _, tool := range []string{"stty", "arecord", "aplay"} {
		if _, err := exec.LookPath(tool); err != nil {
			fatalf("falta la herramienta %q; instálala (por ejemplo, el paquete alsa-utils) y vuelve a intentar", tool)
		}
	}
	restore, err := makeRawTerminal()
	if err != nil {
		fatalf("no se pudo preparar la terminal: %v", err)
	}
	defer restore()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		stopActiveRecording()
		restore()
		fmt.Println("\n[cliente] saliendo...")
		os.Exit(0)
	}()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	fmt.Printf("[cliente] conectando a %s...\n", wsURL)
	conn, err := dialWithRetry(ctx, wsURL, connectTimeout)
	if err != nil {
		fatalf("%v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")

	keys := make(chan byte)
	go func() {
		buf := make([]byte, 1)
		for {
			n, err := os.Stdin.Read(buf)
			if n == 1 {
				keys <- buf[0]
			}
			if err != nil {
				return
			}
		}
	}()

	fmt.Println("[cliente] listo. Espacio: grabar / detener y enviar. q: salir.")
	for {
		select {
		case key := <-keys:
			switch key {
			case ' ':
				handleCommand(ctx, conn, keys, maxSeconds, replyTimeout)
			case 'q', 'Q':
				fmt.Println("[cliente] hasta luego.")
				return
			}
		}
	}
}

func handleCommand(ctx context.Context, conn *websocket.Conn, keys <-chan byte, maxSeconds int, replyTimeout time.Duration) {
	rec, err := startRecording(micDevice)
	if err != nil {
		fmt.Printf("[cliente] no se pudo abrir el micrófono: %v\n", err)
		return
	}
	activeMu.Lock()
	activeRec = rec
	activeMu.Unlock()

	recordStart := time.Now()
	fmt.Println("[cliente] grabando... pulsa Espacio para detener y enviar.")
	maxTimer := time.NewTimer(time.Duration(maxSeconds) * time.Second)
	defer maxTimer.Stop()

	var pcm []byte
	timedOut := false
loop:
	for {
		select {
		case <-maxTimer.C:
			timedOut = true
			pcm = rec.stop()
			break loop
		case key := <-keys:
			switch key {
			case ' ':
				pcm = rec.stop()
				break loop
			case 'q', 'Q':
				rec.stop()
				activeMu.Lock()
				activeRec = nil
				activeMu.Unlock()
				fmt.Println("\n[cliente] grabación descartada; hasta luego.")
				os.Exit(0)
			}
		}
	}
	activeMu.Lock()
	activeRec = nil
	activeMu.Unlock()
	recordDur := time.Since(recordStart)
	if timedOut {
		fmt.Printf("[cliente] grabación detenida al alcanzar el máximo de %ds (%.2fs)\n", maxSeconds, recordDur.Seconds())
	} else {
		fmt.Printf("[cliente] grabación detenida (%.2fs, %d bytes)\n", recordDur.Seconds(), len(pcm))
	}
	if len(pcm) < 2 {
		fmt.Println("[cliente] no se capturó audio; revisa el micrófono y vuelve a intentar.")
		return
	}
	if len(pcm)%2 != 0 {
		pcm = pcm[:len(pcm)-1]
	}

	sendStart := time.Now()
	writeCtx, writeCancel := context.WithTimeout(ctx, 10*time.Second)
	err = conn.Write(writeCtx, websocket.MessageBinary, pcm)
	writeCancel()
	if err != nil {
		fmt.Printf("[cliente] error al enviar el audio: %v\n", err)
		return
	}
	fmt.Println("[cliente] procesando comando...")
	readCtx, readCancel := context.WithTimeout(ctx, replyTimeout)
	typ, resp, err := conn.Read(readCtx)
	readCancel()
	if err != nil {
		fmt.Printf("[cliente] error al recibir la respuesta: %v\n", err)
		return
	}
	if typ != websocket.MessageBinary || len(resp) == 0 {
		fmt.Println("[cliente] respuesta vacía o con formato inesperado.")
		return
	}
	elapsed := time.Since(sendStart)
	fmt.Printf("[cliente] respuesta recibida (%d bytes, %.2fs); reproduciendo...\n", len(resp), elapsed.Seconds())
	playStart := time.Now()
	if err := play(resp, spkDevice); err != nil {
		fmt.Printf("[cliente] no se pudo reproducir la respuesta: %v\n", err)
		return
	}
	fmt.Printf("[cliente] reproducción terminada (%.2fs). Listo para el siguiente comando.\n", time.Since(playStart).Seconds())
}

type recording struct {
	cmd      *exec.Cmd
	buf      bytes.Buffer
	done     chan struct{}
	stopOnce sync.Once
}

func startRecording(device string) (*recording, error) {
	args := []string{"-f", "S16_LE", "-r", "16000", "-c", "1", "-t", "raw", "-q"}
	if device != "" {
		args = append(args, "-D", device)
	}
	cmd := exec.Command("arecord", args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("iniciar arecord: %w", err)
	}
	r := &recording{cmd: cmd, done: make(chan struct{})}
	go func() {
		_, _ = io.Copy(&r.buf, stdout)
		_ = cmd.Wait()
		close(r.done)
	}()
	return r, nil
}

func (r *recording) stop() []byte {
	r.stopOnce.Do(func() {
		if r.cmd.Process != nil {
			_ = r.cmd.Process.Signal(os.Interrupt)
		}
		select {
		case <-r.done:
		case <-time.After(3 * time.Second):
			if r.cmd.Process != nil {
				_ = r.cmd.Process.Kill()
			}
			<-r.done
		}
	})
	if len(r.buf.Bytes()) == 0 {
		return nil
	}
	return append([]byte(nil), r.buf.Bytes()...)
}

func stopActiveRecording() {
	activeMu.Lock()
	rec := activeRec
	activeRec = nil
	activeMu.Unlock()
	if rec != nil {
		_ = rec.stop()
	}
}

func play(pcm []byte, device string) error {
	args := []string{"-f", "S16_LE", "-r", "16000", "-c", "1", "-t", "raw", "-q"}
	if device != "" {
		args = append(args, "-D", device)
	}
	cmd := exec.Command("aplay", args...)
	cmd.Stdin = bytes.NewReader(pcm)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("aplay: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func makeRawTerminal() (func(), error) {
	savedCmd := exec.Command("stty", "-g")
	savedCmd.Stdin = os.Stdin
	saved, err := savedCmd.Output()
	if err != nil {
		return nil, fmt.Errorf("stty -g: %w", err)
	}
	rawCmd := exec.Command("stty", "-echo", "-icanon", "min", "1", "time", "0")
	rawCmd.Stdin = os.Stdin
	if err := rawCmd.Run(); err != nil {
		return nil, fmt.Errorf("stty raw: %w", err)
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			restoreCmd := exec.Command("stty", strings.TrimSpace(string(saved)))
			restoreCmd.Stdin = os.Stdin
			_ = restoreCmd.Run()
		})
	}, nil
}

func dialWithRetry(ctx context.Context, wsURL string, timeout time.Duration) (*websocket.Conn, error) {
	deadline := time.Now().Add(timeout)
	waiting := false
	var lastErr error
	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		dialCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		conn, _, err := websocket.Dial(dialCtx, wsURL, nil)
		cancel()
		if err == nil {
			conn.SetReadLimit(16 << 20)
			return conn, nil
		}
		lastErr = err
		if !waiting {
			fmt.Println("[cliente] esperando a que el servidor esté listo...")
			waiting = true
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("no se pudo conectar a %s: %w", wsURL, lastErr)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envSeconds(key string, def int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	var n int
	if _, err := fmt.Sscanf(v, "%d", &n); err != nil || n <= 0 {
		return def
	}
	return n
}

func envDuration(key string, def time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return def
	}
	return d
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "[cliente] "+format+"\n", args...)
	os.Exit(1)
}
