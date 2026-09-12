// Package config loads and persists the panel's on-disk configuration.
package config

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// FileRoot is one directory exposed to the file manager. Everything outside
// the declared roots is unreachable, so this list is the containment boundary.
type FileRoot struct {
	Name  string `yaml:"name"`
	Path  string `yaml:"path"`
	Write bool   `yaml:"write"`
}

// Service is a process the panel supervises.
type Service struct {
	Name        string            `yaml:"name"`
	Command     string            `yaml:"command"`
	Dir         string            `yaml:"dir"`
	Env         map[string]string `yaml:"env"`
	AutoStart   bool              `yaml:"autostart"`
	AutoRestart bool              `yaml:"autorestart"`
	// StopSignal is the signal sent on stop: TERM (default), INT, HUP or KILL.
	StopSignal string `yaml:"stop_signal"`
}

// validServiceName bounds what a service may be called. The name is a path
// segment in /api/services/{name}/… and a key in the supervisor's map, so a
// slash would break routing and whitespace or control characters make a name
// impossible to type reliably. Non-ASCII is fine — the client percent-encodes
// the segment and Go's ServeMux hands back the decoded value — so a Chinese
// service name works.
func validServiceName(name string) bool {
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 64 {
		return false
	}
	// A leading dot hides the name in anything that treats it as a dotfile, and
	// rules out "." and ".." as a side effect.
	if strings.HasPrefix(name, ".") {
		return false
	}
	for _, r := range name {
		if r == '/' || r == '\\' || unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

var envKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// StopSignals are the signals a service may be stopped with.
var StopSignals = []string{"TERM", "INT", "HUP", "QUIT", "KILL"}

// Normalize fills in defaults and trims the fields a human may have padded.
func (s *Service) Normalize() {
	s.Name = strings.TrimSpace(s.Name)
	s.Command = strings.TrimSpace(s.Command)
	s.Dir = strings.TrimSpace(s.Dir)
	s.StopSignal = strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(s.StopSignal), "SIG"))
	if s.StopSignal == "" {
		s.StopSignal = "TERM"
	}
	if len(s.Env) == 0 {
		s.Env = nil
	}
}

// Validate rejects a service definition the panel cannot run safely. It is the
// gate for definitions arriving over HTTP, where nothing else has vetted them.
func (s *Service) Validate() error {
	switch {
	case s.Name == "":
		return errors.New("服务名不能为空")
	case !validServiceName(s.Name):
		return errors.New("服务名不能含有空格、斜杠或控制字符，不能以点开头，最长 64 字")
	case s.Command == "":
		return errors.New("启动命令不能为空")
	case strings.ContainsRune(s.Command, 0):
		return errors.New("启动命令里不能有空字节")
	case s.Dir != "" && !path.IsAbs(filepath.ToSlash(s.Dir)):
		return errors.New("工作目录必须是绝对路径")
	case !slices.Contains(StopSignals, s.StopSignal):
		return fmt.Errorf("停止信号必须是 %s 之一", strings.Join(StopSignals, "、"))
	}

	for k, v := range s.Env {
		if !envKeyPattern.MatchString(k) {
			return fmt.Errorf("环境变量名 %q 不合法", k)
		}
		if strings.ContainsRune(v, 0) {
			return fmt.Errorf("环境变量 %s 的值里不能有空字节", k)
		}
	}
	return nil
}

// BatteryConfig holds what the panel cannot discover about the battery on its
// own. Android denies /sys/class/power_supply to untrusted apps, so the charge
// level has to be read from a thermal zone whose meaning only a human can
// confirm, and the pack capacity is not exposed anywhere at all.
type BatteryConfig struct {
	// ChargeZoneType is the /sys/class/thermal zone *type* string whose value is
	// the charge percentage — on Qualcomm devices usually "soc", which is State
	// Of Charge and not the system-on-chip temperature. Empty disables it.
	//
	// Matched by type rather than by zone number: the numbering shifts between
	// kernel builds, the type strings do not.
	ChargeZoneType string `yaml:"charge_zone_type" json:"charge_zone_type"`

	// CapacityMAh is the pack's nominal capacity, used only to estimate
	// remaining runtime. Read it off the battery or the spec sheet; the kernel's
	// charge_full lives in the directory Android denies.
	CapacityMAh int `yaml:"capacity_mah" json:"capacity_mah"`
}

// Config is the whole panel configuration.
type Config struct {
	Listen       string `yaml:"listen"`
	PasswordHash string `yaml:"password_hash"`
	SessionHours int    `yaml:"session_hours"`
	// SampleSeconds is how often metrics are collected. History depth is
	// HistoryHours; both together decide the in-memory ring buffer size.
	SampleSeconds int           `yaml:"sample_seconds"`
	HistoryHours  int           `yaml:"history_hours"`
	Shell         string        `yaml:"shell"`
	TerminalRows  int           `yaml:"terminal_rows"`
	TerminalCols  int           `yaml:"terminal_cols"`
	FileRoots     []FileRoot    `yaml:"file_roots"`
	Services      []Service     `yaml:"services"`
	Battery       BatteryConfig `yaml:"battery"`

	// mu serialises the read-modify-write of Save. The service list is editable
	// from the web UI, so two requests can arrive at once.
	mu   sync.Mutex `yaml:"-"`
	path string     `yaml:"-"`
}

// BatterySettings returns the battery configuration.
func (c *Config) BatterySettings() BatteryConfig {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Battery
}

// SetBatterySettings validates, applies and persists the battery configuration.
// Like SetServices, the file is written before the caller acts on the change.
func (c *Config) SetBatterySettings(next BatteryConfig) error {
	next.ChargeZoneType = strings.TrimSpace(next.ChargeZoneType)
	switch {
	case len(next.ChargeZoneType) > 64:
		return errors.New("thermal zone 的 type 名称过长")
	case strings.ContainsAny(next.ChargeZoneType, "/\\\x00"):
		return errors.New("thermal zone 的 type 名称不能含有斜杠或空字节")
	case next.CapacityMAh < 0 || next.CapacityMAh > 100000:
		return errors.New("电池容量必须在 0 到 100000 mAh 之间，0 表示不填")
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	previous := c.Battery
	c.Battery = next
	if err := c.saveLocked(); err != nil {
		c.Battery = previous
		return err
	}
	return nil
}

// Default returns a configuration that is safe to run unattended: it listens
// on the loopback interface only, so reaching the panel from the LAN requires
// an explicit edit.
func Default() *Config {
	return &Config{
		Listen:        "127.0.0.1:8080",
		SessionHours:  720,
		SampleSeconds: 3,
		HistoryHours:  24,
		Shell:         "/bin/bash",
		TerminalRows:  24,
		TerminalCols:  80,
		FileRoots:     []FileRoot{{Name: "root", Path: "/", Write: true}},
	}
}

// Load reads the config at path, filling in defaults for absent fields. A
// missing file is not an error: the defaults are written back so the operator
// has something to edit.
func Load(path string) (*Config, error) {
	cfg := Default()
	cfg.path = path

	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, cfg.Save()
	}
	if err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(raw, cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	cfg.path = path
	cfg.normalize()
	return cfg, nil
}

func (c *Config) normalize() {
	d := Default()
	if c.Listen == "" {
		c.Listen = d.Listen
	}
	if c.SessionHours <= 0 {
		c.SessionHours = d.SessionHours
	}
	if c.SampleSeconds <= 0 {
		c.SampleSeconds = d.SampleSeconds
	}
	if c.HistoryHours <= 0 {
		c.HistoryHours = d.HistoryHours
	}
	if c.Shell == "" {
		c.Shell = d.Shell
	}
	if c.TerminalRows <= 0 {
		c.TerminalRows = d.TerminalRows
	}
	if c.TerminalCols <= 0 {
		c.TerminalCols = d.TerminalCols
	}
	if len(c.FileRoots) == 0 {
		c.FileRoots = d.FileRoots
	}
	for i := range c.Services {
		c.Services[i].Normalize()
	}
}

// SetServices replaces the service list and persists it. The caller applies the
// change to the running supervisor only after this returns, so a config file
// that cannot be written leaves the panel exactly as it was rather than
// silently forgetting the edit on the next restart.
func (c *Config) SetServices(services []Service) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	previous := c.Services
	c.Services = services
	if err := c.saveLocked(); err != nil {
		c.Services = previous
		return err
	}
	return nil
}

// Save writes the config back, keeping it readable only by the owner because
// it holds the password hash.
func (c *Config) Save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.saveLocked()
}

// savedHeader is prepended on every write. The file is rewritten by
// -set-password and by every service edit made from the web UI, and yaml.Marshal
// cannot preserve the comments a hand-edited file had, so the least surprising
// thing is to say so in the file itself.
const savedHeader = "# 本文件由面板自动写入：-set-password，以及在网页上新建 / 修改 / 删除服务时。\n" +
	"# 重写不会保留手写的注释；带完整注释的字段说明见 panel.yaml.example。\n\n"

func (c *Config) saveLocked() error {
	raw, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(c.path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(c.path, append([]byte(savedHeader), raw...), 0o600)
}

// Path is where this config was loaded from.
func (c *Config) Path() string { return c.path }
