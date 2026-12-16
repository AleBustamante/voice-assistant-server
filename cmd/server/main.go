// Command server is the entry point of the voice assistant server. The
// command orchestrator and satellite gateway arrive in later plans; for now
// it checks configuration and loads the tool catalog.
package main

import (
	"flag"
	"log"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
	"github.com/AleBustamante/voice-assistant-server/internal/config"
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
	log.Printf("startup check ok: Home Assistant %s, %d tools loaded", cfg.HomeAssistant.URL, len(cat.Tools()))
}
