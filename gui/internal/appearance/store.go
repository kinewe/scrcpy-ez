// Package appearance persists the user's local EZ appearance and image assets.
package appearance

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"
)

const maxImageBytes = 2 * 1024 * 1024

var (
	identifier = regexp.MustCompile(`^[0-9a-f]{32}$`)
	color      = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

type Picture struct {
	Asset    string  `json:"asset"`
	Fit      string  `json:"fit"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Zoom     float64 `json:"zoom"`
	Rotation int     `json:"rotation"`
}

type Skin struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Light      Picture `json:"light"`
	Dark       Picture `json:"dark"`
	Material   string  `json:"material"`
	Accent     string  `json:"accent"`
	Brightness int     `json:"brightness"`
	Shade      int     `json:"shade"`
	Blur       int     `json:"blur"`
}

type State struct {
	Schema  int    `json:"schema"`
	Mode    string `json:"mode"`
	Palette string `json:"palette,omitempty"`
	Active  string `json:"active"`
	Skins   []Skin `json:"skins"`
}

type Store struct {
	dir   string
	mu    sync.Mutex
	state State
}

func Open(dir string) (*Store, error) {
	s := &Store{dir: dir, state: State{Schema: 1, Mode: "light", Skins: []Skin{}}}
	data, err := readLimited(filepath.Join(dir, "appearance.json"), 64*1024)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		return s, err
	}
	if err := state.validate(); err != nil {
		return s, err
	}
	s.state = state
	return s, nil
}

func (s *Store) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.state
	state.Skins = append([]Skin{}, state.Skins...)
	return state
}

func (s *Store) Save(state State, uploads map[string]string) error {
	if err := state.validate(); err != nil {
		return err
	}
	if len(uploads) > 2 {
		return errors.New("一次最多保存两张新图片")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, encoded := range uploads {
		if !state.hasAsset(id) || !identifier.MatchString(id) || len(encoded) > base64.StdEncoding.EncodedLen(maxImageBytes) {
			return errors.New("图片素材无效或过大")
		}
		data, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return errors.New("图片编码无效")
		}
		if _, err := imageFormat(data); err != nil {
			return err
		}
		path := s.assetPath(id)
		existing, err := readLimited(path, maxImageBytes)
		if err == nil {
			if !bytes.Equal(existing, data) {
				return errors.New("图片标识已经被使用")
			}
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := atomicWrite(path, data); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicWrite(filepath.Join(s.dir, "appearance.json"), data); err != nil {
		return err
	}
	s.state = state
	return nil
}

func (s *Store) Image(id string) (string, error) {
	if !identifier.MatchString(id) {
		return "", errors.New("图片标识无效")
	}
	s.mu.Lock()
	ok := s.state.hasAsset(id)
	s.mu.Unlock()
	if !ok {
		return "", errors.New("找不到这张皮肤图片")
	}
	data, err := readLimited(s.assetPath(id), maxImageBytes)
	if err != nil {
		return "", err
	}
	format, err := imageFormat(data)
	if err != nil {
		return "", err
	}
	return "data:image/" + format + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

func (s *Store) assetPath(id string) string {
	return filepath.Join(s.dir, "images", id+".img")
}

func (s State) hasAsset(id string) bool {
	for _, skin := range s.Skins {
		if skin.Light.Asset == id || skin.Dark.Asset == id {
			return true
		}
	}
	return false
}

func (s State) validate() error {
	if s.Schema != 1 || (s.Mode != "light" && s.Mode != "dark" && s.Mode != "system") || len(s.Skins) > 12 {
		return errors.New("外观设置格式无效")
	}
	switch {
	case s.Palette == "":
	case s.Mode == "light" && (s.Palette == "mist" || s.Palette == "sand"):
	case s.Mode == "dark" && (s.Palette == "pine" || s.Palette == "dusk"):
	default:
		return errors.New("主题配色无效")
	}
	active := s.Active == ""
	ids := make(map[string]bool)
	for _, skin := range s.Skins {
		if ids[skin.ID] || !identifier.MatchString(skin.ID) || strings.TrimSpace(skin.Name) == "" || utf8.RuneCountInString(skin.Name) > 32 ||
			!color.MatchString(skin.Accent) || skin.Brightness < 60 || skin.Brightness > 120 || skin.Shade < 0 || skin.Shade > 65 || skin.Blur < 4 || skin.Blur > 20 ||
			(skin.Material != "solid" && skin.Material != "translucent" && skin.Material != "glass") || !skin.Light.valid() || !skin.Dark.valid() {
			return errors.New("皮肤配置无效")
		}
		ids[skin.ID] = true
		active = active || s.Active == skin.ID
	}
	if !active {
		return errors.New("找不到当前皮肤")
	}
	return nil
}

func (p Picture) valid() bool {
	if p.Asset == "" {
		return true
	}
	return identifier.MatchString(p.Asset) && (p.Fit == "cover" || p.Fit == "contain") &&
		!math.IsNaN(p.X) && !math.IsNaN(p.Y) && !math.IsNaN(p.Zoom) && p.X >= 0 && p.X <= 1 && p.Y >= 0 && p.Y <= 1 &&
		p.Zoom >= 1 && p.Zoom <= 3 && p.Rotation >= 0 && p.Rotation < 360 && p.Rotation%90 == 0
}

func imageFormat(data []byte) (string, error) {
	if len(data) > maxImageBytes {
		return "", errors.New("保存后的图片超过 2 MB")
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") || config.Width < 1 || config.Height < 1 || config.Width > 2560 || config.Height > 2560 {
		return "", errors.New("无法读取皮肤图片")
	}
	return format, nil
}

func readLimited(path string, max int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, max+1))
	if int64(len(data)) > max {
		return nil, fmt.Errorf("外观文件超出大小限制")
	}
	return data, err
}

func atomicWrite(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".appearance-*")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	_, writeErr := file.Write(data)
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
