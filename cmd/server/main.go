// Command server is the entry point of the voice assistant server. It loads
// configuration, the tool catalog, and the models; takes the first home
// snapshot and preloads the prompt cache for every satellite; starts the
// periodic home refresh and the satellite gateway; reloads on SIGHUP and
// regenerates the prompt cache when the home context changes; and stops on
// SIGINT or SIGTERM.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
	"github.com/AleBustamante/voice-assistant-server/internal/config"
	"github.com/AleBustamante/voice-assistant-server/internal/demolog"
	"github.com/AleBustamante/voice-assistant-server/internal/gateway"
	"github.com/AleBustamante/voice-assistant-server/internal/homeassistant"
	"github.com/AleBustamante/voice-assistant-server/internal/homeservice"
	"github.com/AleBustamante/voice-assistant-server/internal/interpretation"
	"github.com/AleBustamante/voice-assistant-server/internal/modelfile"
	"github.com/AleBustamante/voice-assistant-server/internal/orchestrator"
	"github.com/AleBustamante/voice-assistant-server/internal/sherpa"
	"github.com/AleBustamante/voice-assistant-server/internal/slm"
	"github.com/AleBustamante/voice-assistant-server/internal/voice"
)

func main() {
	configPath := flag.String("config", "", "path to the JSON configuration file (optional; environment variables override it)")
	demoMode := flag.Bool("demo", false, "print readable Spanish demo events instead of technical logs")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("configuration: %v (set HA_URL and HA_TOKEN or pass -config)", err)
	}
	cat, err := catalog.Load()
	if err != nil {
		log.Fatalf("tool catalog: %v", err)
	}
	if cat.Hash() != catalog.ExpectedSHA256 {
		log.Fatalf("tool catalog hash %s does not match expected %s", cat.Hash(), catalog.ExpectedSHA256)
	}
	if err := verifyModels(cfg); err != nil {
		log.Fatalf("models: %v", err)
	}
	ha, err := homeassistant.New(cfg.HomeAssistant)
	if err != nil {
		log.Fatalf("home assistant: %v", err)
	}

	slmRuntime, err := slm.New(slm.Options{
		ModelPath:    cfg.Models.SLM,
		SHA256:       cfg.Checksums.SLM,
		Threads:      cfg.Inference.Threads,
		ContextSize:  cfg.Inference.ContextSize,
		MaxNewTokens: cfg.Inference.MaxNewTokens,
		Quiet:        *demoMode,
	})
	if err != nil {
		log.Fatalf("slm runtime: %v", err)
	}
	defer slmRuntime.Close()

	sherpaEngine, err := sherpa.New(sherpa.Options{
		VADPath:   cfg.Models.VAD,
		VADSHA256: cfg.Checksums.VAD,
		STTDir:    cfg.Models.STT,
		STTFiles:  cfg.Checksums.STT,
		TTSDir:    cfg.Models.TTS,
		TTSFiles:  cfg.Checksums.TTS,
		Threads:   cfg.Inference.Threads,
	})
	if err != nil {
		log.Fatalf("voice adapter: %v", err)
	}
	defer sherpaEngine.Close()

	var presenter *demolog.Presenter
	techLog := log.Default()
	if *demoMode {
		presenter = demolog.NewPresenter(os.Stdout)
		techLog = log.New(io.Discard, "", 0)
	}

	homeSvc := homeservice.New(cat, ha, cfg.Home.RefreshInterval(), techLog)
	voiceSvc := voice.New(sherpaEngine, sherpaEngine, techLog)
	interpSvc := interpretation.New(cat, slmRuntime, techLog)
	orch := orchestrator.New(voiceSvc, interpSvc, homeSvc, techLog)
	if presenter != nil {
		interpSvc.SetObserver(presenter)
		orch.SetObserver(presenter)
	}

	satellites := make([]gateway.Satellite, 0, len(cfg.Satellites))
	for _, s := range cfg.Satellites {
		satellites = append(satellites, gateway.Satellite{ID: s.ID, Area: s.Area})
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Startup is synchronous: the first snapshot and every satellite prompt
	// cache must be ready before the gateway accepts connections.
	if err := homeSvc.Reload(ctx); err != nil {
		log.Fatalf("initial home snapshot: %v", err)
	}
	snap := homeSvc.Snapshot()
	if presenter != nil {
		fmt.Printf("[demo] Home Assistant en %s\n", cfg.HomeAssistant.URL)
	}
	for _, s := range satellites {
		start := time.Now()
		if _, err := interpSvc.Prepare(ctx, s.ID, s.Area, snap.Entities); err != nil {
			log.Fatalf("prompt cache preload for satellite %s: %v", s.ID, err)
		}
		d := time.Since(start)
		if presenter != nil {
			presenter.Observe(demolog.Event{Kind: demolog.KindPreload, Satellite: s.ID, Duration: d, Entities: len(snap.Entities)})
		} else {
			log.Printf("prompt cache preloaded for satellite %s: %d entities (%s)", s.ID, len(snap.Entities), d.Round(time.Millisecond))
		}
	}

	gw, err := gateway.New(gateway.Config{
		Listen:        cfg.Gateway.Listen,
		MaxAudioBytes: cfg.Gateway.MaxAudioBytes(),
		Satellites:    satellites,
	}, orch, techLog)
	if err != nil {
		log.Fatalf("gateway: %v", err)
	}

	reload := make(chan os.Signal, 1)
	signal.Notify(reload, syscall.SIGHUP)
	defer signal.Stop(reload)

	go homeSvc.Run(ctx)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-reload:
				// Refresh logs its own errors.
				_ = homeSvc.Reload(ctx)
			}
		}
	}()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-homeSvc.Changes():
				regeneratePrompts(ctx, interpSvc, satellites, homeSvc.Snapshot(), presenter)
			}
		}
	}()

	if presenter != nil {
		fmt.Printf("[demo] servidor listo: %d herramientas, %d satélites, gateway %s\n", len(cat.Tools()), len(satellites), cfg.Gateway.Listen)
	} else {
		log.Printf("startup check ok: Home Assistant %s, %d tools loaded, home refresh every %s, gateway %s, %d satellites",
			cfg.HomeAssistant.URL, len(cat.Tools()), cfg.Home.RefreshInterval(), cfg.Gateway.Listen, len(satellites))
	}
	if err := gw.Run(ctx); err != nil {
		log.Fatalf("gateway: %v", err)
	}
	if presenter == nil {
		log.Printf("shutting down")
	}
}

func regeneratePrompts(ctx context.Context, interpSvc *interpretation.Service, satellites []gateway.Satellite, snap homeservice.Snapshot, presenter *demolog.Presenter) {
	for _, s := range satellites {
		start := time.Now()
		changed, err := interpSvc.Prepare(ctx, s.ID, s.Area, snap.Entities)
		if err != nil {
			log.Printf("prompt cache regeneration failed for satellite %s: %v", s.ID, err)
			if presenter != nil {
				fmt.Printf("[demo] no se pudo regenerar la caché de prompt para «%s»\n", s.ID)
			}
			continue
		}
		if !changed {
			continue
		}
		d := time.Since(start)
		if presenter != nil {
			presenter.Observe(demolog.Event{Kind: demolog.KindRegenerate, Satellite: s.ID, Duration: d, Entities: len(snap.Entities)})
		} else {
			log.Printf("prompt cache regenerated for satellite %s: %d entities (%s)", s.ID, len(snap.Entities), d.Round(time.Millisecond))
		}
	}
}

func verifyModels(cfg config.Config) error {
	if err := modelfile.VerifyFile(cfg.Models.SLM, cfg.Checksums.SLM); err != nil {
		return fmt.Errorf("slm: %w", err)
	}
	if err := modelfile.VerifyFile(cfg.Models.VAD, cfg.Checksums.VAD); err != nil {
		return fmt.Errorf("vad: %w", err)
	}
	if err := modelfile.VerifyDir(cfg.Models.STT, cfg.Checksums.STT); err != nil {
		return fmt.Errorf("stt: %w", err)
	}
	if err := modelfile.VerifyDir(cfg.Models.TTS, cfg.Checksums.TTS); err != nil {
		return fmt.Errorf("tts: %w", err)
	}
	return nil
}
