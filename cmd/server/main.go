// Command server is the entry point of the voice assistant server. It loads
// configuration and the tool catalog, starts the home service refresh loop,
// reloads the home snapshot on SIGHUP, and stops on SIGINT or SIGTERM. The
// command orchestrator, voice pipeline, and satellite gateway arrive in later
// plans.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
	"github.com/AleBustamante/voice-assistant-server/internal/config"
	"github.com/AleBustamante/voice-assistant-server/internal/homeassistant"
	"github.com/AleBustamante/voice-assistant-server/internal/homeservice"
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
	ha, err := homeassistant.New(cfg.HomeAssistant)
	if err != nil {
		log.Fatalf("home assistant: %v", err)
	}

	svc := homeservice.New(cat, ha, cfg.Home.RefreshInterval(), log.Default())
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	reload := make(chan os.Signal, 1)
	signal.Notify(reload, syscall.SIGHUP)
	defer signal.Stop(reload)

	go svc.Run(ctx)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-reload:
				// Refresh logs its own errors.
				_ = svc.Reload(ctx)
			}
		}
	}()

	log.Printf("startup check ok: Home Assistant %s, %d tools loaded, home refresh every %s",
		cfg.HomeAssistant.URL, len(cat.Tools()), cfg.Home.RefreshInterval())
	<-ctx.Done()
	log.Printf("shutting down")
}
