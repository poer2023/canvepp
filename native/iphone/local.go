package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"canvepp/native/internal/companion"
	"github.com/nsgo-dev/nsgo/core"
)

const credentialsAccount = "desktop-pairing"

func loadCredentials(secrets core.Secrets) (companion.Credentials, error) {
	value, ok, err := secrets.Get(credentialsAccount)
	if err != nil || !ok {
		return companion.Credentials{}, err
	}
	var saved companion.Credentials
	if err := json.Unmarshal([]byte(value), &saved); err != nil {
		return companion.Credentials{}, err
	}
	if saved.Fingerprint == "" || saved.Token == "" {
		return companion.Credentials{}, errors.New("incomplete pairing credentials")
	}
	return saved, nil
}

func saveCredentials(secrets core.Secrets, value companion.Credentials) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return secrets.Set(credentialsAccount, string(data))
}

func (a *phone) writeCredentials(value companion.Credentials) error {
	a.credentialMu.Lock()
	defer a.credentialMu.Unlock()
	return a.savePairing(value)
}

func (a *phone) savePairing(value companion.Credentials) error {
	err := saveCredentials(a.secrets, value)
	a.diagf("save pairing result=%s", credentialErrorReason(err))
	return err
}

func (a *phone) persistAddresses(previous, updated companion.Credentials) {
	a.credentialMu.Lock()
	defer a.credentialMu.Unlock()
	current, err := loadCredentials(a.secrets)
	if err != nil {
		a.diagf("read pairing before updating addresses failed err=%s", credentialErrorReason(err))
		return
	}
	// A manual edit, re-pair or removal may have completed during the probe.
	if current.Token == previous.Token && current.Fingerprint == previous.Fingerprint &&
		slices.Equal(current.Addresses, previous.Addresses) {
		_ = a.savePairing(updated)
	}
}

func identity(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

type selectionTarget struct {
	NodeID     string                `json:"nodeId,omitempty"`
	References []companion.Reference `json:"references"`
}

type draft struct {
	Prompt     string `json:"prompt,omitempty"`
	Width      string `json:"width"`
	Height     string `json:"height"`
	Count      string `json:"count"`
	Quality    string `json:"quality,omitempty"`
	AutoPixels bool   `json:"autoPixels,omitempty"`
}

func newDraft(defaults companion.Params) draft {
	return draft{AutoPixels: true}.withParams(defaults)
}

func (d draft) withParams(p companion.Params) draft {
	d.Width, d.Height, d.Count = numberText(p.Width), numberText(p.Height), numberText(p.Count)
	d.Quality = p.Quality
	return d
}

func numberText(n int) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func (d draft) params() companion.Params {
	return companion.Params{Width: positiveInt(d.Width), Height: positiveInt(d.Height), Count: positiveInt(d.Count), Quality: d.Quality}
}

func positiveInt(text string) int {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || n < 1 {
		return 0
	}
	return n
}

func (d draft) commandParams(qualitySelectable bool) (companion.Params, error) {
	p := d.params()
	if p.Width < 64 || p.Width > 8192 || p.Height < 64 || p.Height > 8192 {
		return p, errors.New("宽和高须在 64 到 8192 像素之间。")
	}
	if p.Count < 1 || p.Count > 4 {
		return p, errors.New("生成张数须为 1 至 4 张。")
	}
	if !qualitySelectable {
		p.Quality = ""
	}
	return p, nil
}

type viewport struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Zoom float64 `json:"zoom"`
}

type commandRecord struct {
	Command companion.Command  `json:"command"`
	Pairing string             `json:"pairing"`
	Receipt *companion.Receipt `json:"receipt,omitempty"`
	Failure string             `json:"failure,omitempty"`
}

func (r commandRecord) pending() bool {
	return r.Receipt == nil && r.Failure == ""
}

type hostState struct {
	Projects []companion.Project `json:"projects,omitempty"`
	Drafts   map[string]draft    `json:"drafts,omitempty"`
	Views    map[string]viewport `json:"views,omitempty"`
	Commands []commandRecord     `json:"commands,omitempty"`
}

type localState struct {
	Hosts map[string]*hostState `json:"hosts"`
}

func (s *localState) host(key string) *hostState {
	h := s.Hosts[key]
	if h == nil {
		h = &hostState{}
		s.Hosts[key] = h
	}
	if h.Drafts == nil {
		h.Drafts = make(map[string]draft)
	}
	if h.Views == nil {
		h.Views = make(map[string]viewport)
	}
	return h
}

func readLocalState(path string) (localState, error) {
	state := localState{Hosts: make(map[string]*hostState)}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return localState{Hosts: make(map[string]*hostState)}, err
	}
	if state.Hosts == nil {
		state.Hosts = make(map[string]*hostState)
	}
	return state, nil
}

func writeLocalState(path string, state localState) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "companion-state-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := json.NewEncoder(file).Encode(state); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func manualOrigin(text string) (string, error) {
	text = strings.TrimSpace(text)
	defaultPort := strconv.Itoa(companion.DefaultPort)
	if ip, err := netip.ParseAddr(text); err == nil {
		return (&url.URL{Scheme: "https", Host: net.JoinHostPort(ip.String(), defaultPort)}).String(), nil
	}
	if !strings.Contains(text, "://") {
		text = "https://" + text
	}
	u, err := url.Parse(text)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", errors.New("请输入电脑的 HTTPS 地址，例如 192.168.1.20:48371。")
	}
	host, port := u.Hostname(), u.Port()
	if port == "" {
		port = defaultPort
	}
	if n := positiveInt(port); n == 0 || n > 65535 {
		return "", errors.New("端口必须在 1 到 65535 之间。")
	}
	return (&url.URL{Scheme: "https", Host: net.JoinHostPort(host, port)}).String(), nil
}

func mergeAddresses(first, second []string) []string {
	const maxOrigins = 16 // shared transport's origin limit
	merged := make([]string, 0, min(len(first)+len(second), maxOrigins))
	for _, address := range slices.Concat(first, second) {
		if !slices.Contains(merged, address) {
			merged = append(merged, address)
			if len(merged) == maxOrigins {
				break
			}
		}
	}
	return merged
}

func referenceLabel(index int) string {
	var label string
	for index++; index > 0; index = (index - 1) / 26 {
		label = string(rune('A'+(index-1)%26)) + label
	}
	return label
}

func nodeTitle(n companion.Node) string {
	if strings.TrimSpace(n.Name) != "" {
		return n.Name
	}
	switch n.Kind {
	case "text":
		return "文字"
	case "note", "sticky", "sticky_note":
		return "便签"
	default:
		return "图片"
	}
}

func commandTitle(command companion.Command) string {
	if command.Kind == "focus" {
		return "电脑定位"
	}
	return fmt.Sprintf("生成 %d 张", command.Params.Count)
}
