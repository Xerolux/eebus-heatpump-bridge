package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"
)

var sensorID = regexp.MustCompile(`^sensor\.[a-z0-9_]+$`)

type Config struct {
	URL         string `yaml:"url"`
	TokenFile   string `yaml:"token_file"`
	PowerEntity string `yaml:"power_entity"`
}

type IDMConfig struct {
	Cert    string `yaml:"client_cert_file"`
	Private string `yaml:"client_key_file"`
	CA      string `yaml:"ca_file"`
	URL     string `yaml:"url"`
	KeyFile string `yaml:"key_file"`
	EntryID string `yaml:"entry_id"`
}

var idmEntryID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type Observer struct {
	StatusFile string
	keyFile    string
	client     *http.Client
	endpoint   string
	token      string
}

func New(cfg Config) (*Observer, error) {
	base, err := url.Parse(cfg.URL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Hostname() == "" ||
		base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, errors.New("home_assistant.url must be an HTTP(S) base URL")
	}
	if !sensorID.MatchString(cfg.PowerEntity) || cfg.TokenFile == "" {
		return nil, errors.New("home_assistant requires a power sensor entity and token_file")
	}
	secret, err := os.ReadFile(cfg.TokenFile)
	if err != nil {
		return nil, fmt.Errorf("read Home Assistant token file: %w", err)
	}
	token := strings.TrimSpace(string(secret))
	if token == "" || strings.ContainsAny(token, "\r\n") {
		return nil, errors.New("invalid Home Assistant token file")
	}
	return &Observer{
		client: &http.Client{
			Timeout:       4 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		endpoint: base.JoinPath("api", "states", cfg.PowerEntity).String(),
		token:    token,
	}, nil
}

func NewIDM(cfg IDMConfig) (*Observer, error) {
	base, err := url.Parse(cfg.URL)
	if err != nil || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, errors.New("invalid IDM bridge URL")
	}
	ip := net.ParseIP(base.Hostname())
	if base.Scheme != "https" && !(base.Scheme == "http" && ip != nil && ip.IsLoopback()) {
		return nil, errors.New("IDM bridge requires HTTPS outside a loopback IP")
	}
	if !idmEntryID.MatchString(cfg.EntryID) || cfg.KeyFile == "" {
		return nil, errors.New("idm_bridge requires entry_id and key_file")
	}
	if _, err := readKey(cfg.KeyFile); err != nil {
		return nil, err
	}
	security, err := clientTLS(cfg)
	if err != nil {
		return nil, err
	}
	return &Observer{
		keyFile:  cfg.KeyFile,
		client:   &http.Client{Transport: &http.Transport{TLSClientConfig: security, DisableKeepAlives: cfg.Cert != "", IdleConnTimeout: 30 * time.Second}, Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		endpoint: base.JoinPath("api", "idm_heatpump", "bridge", "v1", cfg.EntryID, "power").String(),
	}, nil
}

// Reopen the file on every request to pick up atomic key rotations.
func readKey(path string) (string, error) {
	secret, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New("IDM bridge key file unavailable")
	}
	key := strings.TrimSpace(string(secret))
	if len(key) != 43 || !idmEntryID.MatchString(key) {
		return "", errors.New("invalid IDM bridge key")
	}
	return key, nil
}

func (o *Observer) Capabilities(ctx context.Context) (plant.Capabilities, error) {
	return plant.Capabilities{ReportsElectricalPower: true}, ctx.Err()
}

func (o *Observer) ReadState(ctx context.Context) (plant.State, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.endpoint, nil)
	if err != nil {
		return plant.State{}, errors.New("cannot build Home Assistant request")
	}
	if o.keyFile != "" {
		if data := o.report(); data != "" {
			req.Header.Set("X-IDM-Status", data)
		}
		key, err := readKey(o.keyFile)
		if err != nil {
			return plant.State{}, err
		}
		req.Header.Set("X-IDM-Bridge-Key", key)
	} else {
		req.Header.Set("Authorization", "Bearer "+o.token)
	}
	resp, err := o.client.Do(req)
	if err != nil {
		return plant.State{}, errors.New("power API request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return plant.State{}, fmt.Errorf("Home Assistant returned HTTP %d", resp.StatusCode)
	}
	if o.keyFile != "" {
		var data struct {
			Power      *plant.Watts `json:"electrical_power_w"`
			ObservedAt time.Time    `json:"observed_at"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 16*1024)).Decode(&data); err != nil ||
			data.Power == nil || *data.Power < 0 || data.ObservedAt.IsZero() || time.Since(data.ObservedAt) > plant.MaxObservationAge || time.Until(data.ObservedAt) > plant.MaxObservationSkew {
			return plant.State{}, errors.New("invalid IDM observation")
		}
		return plant.State{ElectricalPower: *data.Power, ObservedAt: data.ObservedAt.UTC()}, nil
	}
	var payload struct {
		State        string    `json:"state"`
		LastReported time.Time `json:"last_reported"`
		LastUpdated  time.Time `json:"last_updated"`
		Attributes   struct {
			Unit string `json:"unit_of_measurement"`
		} `json:"attributes"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&payload); err != nil {
		return plant.State{}, errors.New("invalid Home Assistant sensor response")
	}
	power, err := strconv.ParseFloat(payload.State, 64)
	if err != nil {
		return plant.State{}, errors.New("Home Assistant power sensor is unavailable")
	}
	switch payload.Attributes.Unit {
	case "W":
	case "kW":
		power *= 1000
	default:
		return plant.State{}, errors.New("Home Assistant power sensor must use W or kW")
	}
	power = math.Round(power)
	observed := payload.LastReported
	if observed.IsZero() {
		observed = payload.LastUpdated
	}
	if observed.IsZero() || math.IsNaN(power) || power < 0 || power >= float64(math.MaxInt64) {
		return plant.State{}, errors.New("invalid Home Assistant power observation")
	}
	return plant.State{ObservedAt: observed.UTC(), ElectricalPower: plant.Watts(power)}, nil
}
