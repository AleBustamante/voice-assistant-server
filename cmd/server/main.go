// Command server is the entry point of the voice assistant server. It loads
// configuration, the tool catalog, and the models; starts the home service
// refresh loop and the satellite gateway; reloads the home snapshot on SIGHUP;
// and stops on SIGINT or SIGTERM.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
	"github.com/AleBustamante/voice-assistant-server/internal/config"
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

	homeSvc := homeservice.New(cat, ha, cfg.Home.RefreshInterval(), log.Default())
	voiceSvc := voice.New(sherpaEngine, sherpaEngine, log.Default())
	interpSvc := interpretation.New(cat, slmRuntime, log.Default())
	orch := orchestrator.New(voiceSvc, interpSvc, homeSvc, log.Default())

	satellites := make([]gateway.Satellite, 0, len(cfg.Satellites))
	for _, s := range cfg.Satellites {
		satellites = append(satellites, gateway.Satellite{ID: s.ID, Area: s.Area})
	}
	gw, err := gateway.New(gateway.Config{
		Listen:        cfg.Gateway.Listen,
		MaxAudioBytes: cfg.Gateway.MaxAudioBytes(),
		Satellites:    satellites,
	}, orch, log.Default())
	if err != nil {
		log.Fatalf("gateway: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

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

	log.Printf("startup check ok: Home Assistant %s, %d tools loaded, home refresh every %s, gateway %s, %d satellites",
		cfg.HomeAssistant.URL, len(cat.Tools()), cfg.Home.RefreshInterval(), cfg.Gateway.Listen, len(satellites))
	if err := gw.Run(ctx); err != nil {
		log.Fatalf("gateway: %v", err)
	}
	log.Printf("shutting down")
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
