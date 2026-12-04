package httpproxyreceiver

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/gascoigne-ai/gascoigne-cli/component"
)

func pngOf(t *testing.T, width, height int) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 128, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestShrinkImagesInResult(t *testing.T) {
	r, _, _, _, _ := setup(t)
	r.cfg.MaxImagePixels = 20000
	big := pngOf(t, 400, 200)
	b := map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/png", "data": big}}
	if !r.shrinkImages(t.Context(), b, meta{}) || b["source"].(map[string]any)["data"] == big {
		t.Fatal("image block not shrunk")
	}
	r.cfg.MaxImagePixels = 0
	b2 := map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/png", "data": big}}
	if r.shrinkImages(t.Context(), b2, meta{}) {
		t.Fatal("shrunk with max_image_pixels 0")
	}
}

// Image savings were recorded without agent and model, so they dropped out of
// the per-agent and per-model reports.
func TestImageEventNamesAgentAndModel(t *testing.T) {
	r, _, proxy, _, _ := setup(t)
	led := &memLedger{raw: map[string]string{}}
	r.ledger = led
	r.cfg.MaxImagePixels = 20000
	img := map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/png", "data": pngOf(t, 400, 200)}}
	body, err := json.Marshal(map[string]any{
		"model": "claude-opus-5-5",
		"messages": []any{
			map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": "t1", "name": "Read", "input": map[string]any{"file_path": "/src/a.png"}}}},
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "t1", "content": []any{img}}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	post(t, proxy.URL, body, map[string]string{"User-Agent": "claude-cli/2.0"})

	led.mu.Lock()
	defer led.mu.Unlock()
	var images []component.Event
	for _, ev := range led.events {
		if ev.Route == "image" {
			images = append(images, ev)
		}
	}
	if len(images) != 1 || images[0].Agent != "claude" || images[0].Model != "claude-opus-5-5" {
		t.Fatalf("image events %+v", images)
	}
}
