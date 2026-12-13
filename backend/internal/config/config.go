package config

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

type Config struct {
	ErrorBodyReadTimeout   time.Duration `yaml:"error_body_read_timeout"`
	StreamHeaderTimeout    time.Duration `yaml:"stream_header_timeout"`
	StreamIdleTimeout      time.Duration `yaml:"stream_idle_timeout"`
	StreamMaxDuration      time.Duration `yaml:"stream_max_duration"`
	RequestBodyReadTimeout time.Duration `yaml:"request_body_read_timeout"`
	UpstreamDialTimeout    time.Duration `yaml:"upstream_dial_timeout"`
	TLSHandshakeTimeout    time.Duration `yaml:"upstream_tls_handshake_timeout"`
	NonStreamTimeout       time.Duration `yaml:"non_stream_timeout"`
	ClientWriteTimeout     time.Duration `yaml:"client_write_timeout"`
	FinalWriteBudget       time.Duration `yaml:"final_write_budget"`
	LogLevel               string        `yaml:"log_level"`
	DBOpTimeout            time.Duration `yaml:"db_op_timeout"`
	StartupSweep           bool          `yaml:"startup_sweep"`
	Upstreams              []Upstream    `yaml:"upstreams"`
	Models                 []Model       `yaml:"models"`
}

type Upstream struct {
	Name       string `yaml:"name"`
	BaseURL    string `yaml:"-"`
	Credential string `yaml:"-"`
}

type Model struct {
	Name          string `yaml:"name"`
	Upstream      string `yaml:"upstream"`
	UpstreamModel string `yaml:"upstream_model"`
}

func DatabaseURL() (string, error) {
	password := os.Getenv("AITS_DB_PASSWORD")
	if strings.TrimSpace(password) == "" {
		return "", errors.New("missing AITS_DB_PASSWORD")
	}
	endpoint := url.URL{Scheme: "postgres", Host: "postgres:5432", Path: "/aits", User: url.UserPassword("aits", password),
		RawQuery: "sslmode=disable&timezone=UTC&connect_timeout=3"}
	return endpoint.String(), nil
}

func Load() (Config, error) {
	cfg := Config{StartupSweep: true}
	file, err := os.Open("configs/aits.yaml")
	if err != nil {
		return cfg, errors.New("cannot open configs/aits.yaml")
	}
	defer func() { _ = file.Close() }()
	dec := yaml.NewDecoder(file)
	dec.KnownFields(true)
	if dec.Decode(&cfg) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
		return Config{}, errors.New("invalid configs/aits.yaml or unknown field")
	}
	if v, ok := os.LookupEnv("AITS_LOG_LEVEL"); ok {
		cfg.LogLevel = v
	}
	for name, field := range map[string]*time.Duration{
		"stream_header_timeout":          &cfg.StreamHeaderTimeout,
		"stream_idle_timeout":            &cfg.StreamIdleTimeout,
		"stream_max_duration":            &cfg.StreamMaxDuration,
		"db_op_timeout":                  &cfg.DBOpTimeout,
		"request_body_read_timeout":      &cfg.RequestBodyReadTimeout,
		"upstream_dial_timeout":          &cfg.UpstreamDialTimeout,
		"upstream_tls_handshake_timeout": &cfg.TLSHandshakeTimeout,
		"error_body_read_timeout":        &cfg.ErrorBodyReadTimeout,
		"non_stream_timeout":             &cfg.NonStreamTimeout,
		"client_write_timeout":           &cfg.ClientWriteTimeout,
		"final_write_budget":             &cfg.FinalWriteBudget,
	} {
		if v, ok := os.LookupEnv("AITS_" + strings.ToUpper(name)); ok {
			*field, err = time.ParseDuration(v)
			if err != nil {
				return Config{}, fmt.Errorf("invalid %s", name)
			}
		}
		if *field <= 0 {
			return Config{}, fmt.Errorf("invalid %s", name)
		}
	}
	if v, ok := os.LookupEnv("AITS_STARTUP_SWEEP"); ok {
		cfg.StartupSweep, err = strconv.ParseBool(v)
		if err != nil {
			return Config{}, errors.New("invalid AITS_STARTUP_SWEEP")
		}
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) validate() error {
	if c.TLSHandshakeTimeout >= min(c.NonStreamTimeout, c.StreamHeaderTimeout) {
		return errors.New("invalid upstream_tls_handshake_timeout")
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return errors.New("invalid log_level")
	}
	// 使用稳定名称定位变量，列表重排不会交换不同上游的凭据。
	names := make(map[string]bool)
	valid := regexp.MustCompile("^[a-z][a-z0-9_]*$")
	for i := range c.Upstreams {
		u := &c.Upstreams[i]
		if names[u.Name] || !valid.MatchString(u.Name) {
			return errors.New("invalid or duplicate upstream name")
		}
		names[u.Name] = true
		prefix := "AITS_UPSTREAM_" + strings.ToUpper(u.Name)
		u.BaseURL = os.Getenv(prefix + "_BASE_URL")
		u.Credential = os.Getenv(prefix + "_API_KEY")
		if u.BaseURL == "" {
			return fmt.Errorf("missing %s_BASE_URL", prefix)
		}
		endpoint, err := url.Parse(u.BaseURL)
		if err != nil || endpoint.Hostname() == "" || (endpoint.Scheme != "https" && endpoint.Scheme != "http") ||
			endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
			return fmt.Errorf("invalid upstream base url at index %d", i)
		}
		if strings.TrimSpace(u.Credential) == "" {
			return fmt.Errorf("missing upstream credential at index %d", i)
		}
	}
	seen := make(map[string]bool)
	for _, m := range c.Models {
		if strings.TrimSpace(m.Name) == "" || seen[m.Name] || strings.TrimSpace(m.UpstreamModel) == "" || !names[m.Upstream] {
			return errors.New("invalid model mapping or duplicate model name")
		}
		seen[m.Name] = true
	}
	if len(names) != 1 || len(seen) != 1 {
		return errors.New("expected one upstream and one model")
	}
	return nil
}

func (c Config) Logger() *slog.Logger {
	var level slog.Level
	_ = level.UnmarshalText([]byte(c.LogLevel))
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
}
