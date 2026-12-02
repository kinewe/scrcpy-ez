package appearance

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkinSaveRestoreAndFailure(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "themes")
	store, err := Open(dir)
	if err != nil || store.State().Mode != "light" {
		t.Fatalf("classic default: %v", err)
	}
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 10, 20))); err != nil {
		t.Fatal(err)
	}
	imageID := strings.Repeat("a", 32)
	skinID := strings.Repeat("b", 32)
	encoded := base64.StdEncoding.EncodeToString(imageData.Bytes())
	state := State{Schema: 1, Mode: "system", Active: skinID, Skins: []Skin{{
		ID: skinID, Name: "石墨", Dark: Picture{Asset: imageID, Fit: "cover", X: .3, Y: .7, Zoom: 2, Rotation: 90},
		Material: "glass", Accent: "#43a884", Brightness: 100, Shade: 18, Blur: 14,
	}}}
	if err := store.Save(state, map[string]string{imageID: encoded}); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if value := reopened.State(); value.Mode != "system" || value.Skins[0].Dark != state.Skins[0].Dark {
		t.Fatalf("saved crop was lost: %+v", value)
	}
	if data, err := reopened.Image(imageID); err != nil || data != "data:image/png;base64,"+encoded {
		t.Fatalf("saved image unavailable: %v", err)
	}
	preset := reopened.State()
	preset.Mode, preset.Palette = "dark", "dusk"
	if err := reopened.Save(preset, nil); err != nil {
		t.Fatal(err)
	}
	reopened, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved := reopened.State(); saved.Mode != "dark" || saved.Palette != "dusk" ||
		saved.Active != skinID || saved.Skins[0] != state.Skins[0] {
		t.Fatalf("preset did not preserve the prior skin: %+v", saved)
	}
	if data, err := reopened.Image(imageID); err != nil || data != "data:image/png;base64,"+encoded {
		t.Fatalf("selecting a preset changed the saved image: %v", err)
	}
	for _, invalid := range []State{
		{Schema: 1, Mode: "system", Palette: "dusk"},
		{Schema: 1, Mode: "light", Palette: "pine"},
		{Schema: 1, Mode: "dark", Palette: "unknown"},
	} {
		if err := reopened.Save(invalid, nil); err == nil || reopened.State().Palette != "dusk" {
			t.Fatalf("invalid preset changed saved appearance: %+v", invalid)
		}
	}
	bad := reopened.State()
	bad.Skins[0].Dark.Asset = "../settings"
	if err := reopened.Save(bad, nil); err == nil || reopened.State().Skins[0].Dark.Asset != imageID {
		t.Fatal("invalid draft changed saved appearance")
	}
	if _, err := reopened.Image("../settings"); err == nil {
		t.Fatal("accepted an arbitrary image path")
	}
	if err := os.Remove(reopened.assetPath(imageID)); err != nil {
		t.Fatal(err)
	}
	state.Mode = "dark"
	if err := reopened.Save(state, nil); err != nil {
		t.Fatalf("missing image prevented theme selection: %v", err)
	}
	if _, err := reopened.Image(imageID); !os.IsNotExist(err) {
		t.Fatalf("missing asset should let the UI fall back: %v", err)
	}
}
