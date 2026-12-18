//go:build integration

package integration

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// fixtureNames lists the WAV fixtures required by the integration suite.
var fixtureNames = []string{
	"light_on.wav",
	"light_off.wav",
	"nonexistent_device.wav",
	"no_speech.wav",
}

// fixtureTranscripts are spoken phrases from the recordings. They must never
// appear in server logs.
var fixtureTranscripts = []string{
	"enciende la luz de la sala",
	"apaga la luz de la sala",
	"enciende el horno",
}

// loadAudioFixtures reads and validates every required WAV fixture, returning
// the raw PCM payload for each file.
func loadAudioFixtures(dir string) (map[string][]byte, error) {
	pcm := make(map[string][]byte, len(fixtureNames))
	var missing []string
	for _, name := range fixtureNames {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err != nil {
			missing = append(missing, path)
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read audio fixture %s: %w", path, err)
		}
		raw, err := parseWAVPCM(data)
		if err != nil {
			return nil, fmt.Errorf("audio fixture %s: %w", path, err)
		}
		pcm[name] = raw
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("missing audio fixtures: %s; see docs/dev/how-to/run-integration-test.md to record them",
			strings.Join(missing, ", "))
	}
	return pcm, nil
}

// parseWAVPCM validates a 16 kHz, 16-bit, mono PCM WAV file and returns its
// raw PCM payload without the header.
func parseWAVPCM(data []byte) ([]byte, error) {
	if len(data) < 12 {
		return nil, fmt.Errorf("file is too short to be a WAV file")
	}
	if string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, fmt.Errorf("file is not a RIFF/WAVE file")
	}
	var (
		haveFmt  bool
		format   uint16
		channels uint16
		rate     uint32
		bits     uint16
		pcm      []byte
		haveData bool
	)
	for off := 12; off+8 <= len(data); {
		id := string(data[off : off+4])
		size := int(binary.LittleEndian.Uint32(data[off+4 : off+8]))
		off += 8
		if size < 0 || off+size > len(data) {
			return nil, fmt.Errorf("chunk %q has invalid size %d", id, size)
		}
		body := data[off : off+size]
		switch id {
		case "fmt ":
			if len(body) < 16 {
				return nil, fmt.Errorf("fmt chunk is too short")
			}
			haveFmt = true
			format = binary.LittleEndian.Uint16(body[0:2])
			channels = binary.LittleEndian.Uint16(body[2:4])
			rate = binary.LittleEndian.Uint32(body[4:8])
			bits = binary.LittleEndian.Uint16(body[14:16])
		case "data":
			if haveData {
				return nil, fmt.Errorf("file has more than one data chunk")
			}
			haveData = true
			pcm = body
		}
		off += size
		if size%2 == 1 {
			off++
		}
	}
	if !haveFmt {
		return nil, fmt.Errorf("missing fmt chunk")
	}
	if !haveData {
		return nil, fmt.Errorf("missing data chunk")
	}
	if format != 1 {
		return nil, fmt.Errorf("audio format %d is not PCM", format)
	}
	if channels != 1 {
		return nil, fmt.Errorf("channel count is %d, want 1", channels)
	}
	if rate != 16000 {
		return nil, fmt.Errorf("sample rate is %d, want 16000", rate)
	}
	if bits != 16 {
		return nil, fmt.Errorf("bit depth is %d, want 16", bits)
	}
	if len(pcm) == 0 {
		return nil, fmt.Errorf("audio data is empty")
	}
	if len(pcm)%2 != 0 {
		return nil, fmt.Errorf("audio data has odd byte length %d", len(pcm))
	}
	return pcm, nil
}

// validateResponsePCM checks the 16 kHz 16-bit mono PCM response shape and
// that the audio is not silent.
func validateResponsePCM(pcm []byte, maxBytes int) error {
	if len(pcm) == 0 {
		return fmt.Errorf("response audio is empty")
	}
	if len(pcm)%2 != 0 {
		return fmt.Errorf("response audio has odd byte length %d", len(pcm))
	}
	if len(pcm) > maxBytes {
		return fmt.Errorf("response audio has %d bytes, exceeds maximum %d", len(pcm), maxBytes)
	}
	if rms := pcmRMS(pcm); rms < 0.001 {
		return fmt.Errorf("response audio is silent (RMS %.6f)", rms)
	}
	return nil
}

// pcmRMS returns the normalized root-mean-square of signed 16-bit PCM audio.
func pcmRMS(pcm []byte) float64 {
	n := len(pcm) / 2
	if n == 0 {
		return 0
	}
	var sum float64
	for i := 0; i < n; i++ {
		s := int16(binary.LittleEndian.Uint16(pcm[2*i : 2*i+2]))
		v := float64(s) / 32768.0
		sum += v * v
	}
	return math.Sqrt(sum / float64(n))
}
