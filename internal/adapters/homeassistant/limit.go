package homeassistant

import (
	"context"
	"crypto/rand"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"
)

type ControlConfig struct {
	Enabled bool   `yaml:"enabled"`
	KeyFile string `yaml:"control_key_file"`
	CAFile  string `yaml:"ca_file"`
}

type LimitClient struct {
	config                    ControlConfig
	readFile, endpoint, lease string
	client                    *http.Client
}

func (c *LimitClient) credential() (string, error) {
	for _, path := range []string{c.config.KeyFile, c.readFile} {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 128 {
			return "", errors.New("control requires private regular key files (0600)")
		}
	}
	key, err := readKey(c.config.KeyFile)
	if err != nil {
		return "", err
	}
	read, err := readKey(c.readFile)
	if err != nil || read == key {
		return "", errors.New("separate control and read keys required")
	}
	return key, nil
}

func NewControl(cfg IDMConfig, control ControlConfig, observer *Observer, statusDir string) (*LimitClient, error) {
	base, err := url.Parse(cfg.URL)
	if !control.Enabled || err != nil || base.Scheme != "https" || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" || (base.Path != "" && base.Path != "/") || !idmEntryID.MatchString(cfg.EntryID) {
		return nil, errors.New("experimental control requires explicit consent and direct HTTPS origin")
	}
	tlsConfig, err := clientTLS(cfg)
	if err != nil {
		return nil, err
	}
	if control.CAFile != "" {
		pem, err := os.ReadFile(control.CAFile)
		roots := x509.NewCertPool()
		if err != nil || !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("invalid CA file")
		}
		tlsConfig.RootCAs = roots
	}
	dir, err := os.Stat(statusDir)
	if err != nil || !dir.IsDir() {
		return nil, errors.New("control status directory unavailable")
	}
	for _, path := range []string{cfg.KeyFile, control.KeyFile} {
		parent, err := os.Stat(filepath.Dir(path))
		if err != nil || os.SameFile(dir, parent) {
			return nil, errors.New("keep keys outside the status directory")
		}
	}
	transport := &http.Transport{TLSClientConfig: tlsConfig, DisableKeepAlives: cfg.Cert != "", IdleConnTimeout: 30 * time.Second}
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	c := &LimitClient{config: control, readFile: cfg.KeyFile, endpoint: base.JoinPath("api", "idm_heatpump", "bridge", "v1", cfg.EntryID, "limit").String(), client: client}
	if _, err := c.credential(); err != nil {
		return nil, err
	}
	observer.client = client
	return c, nil
}

var errControl = errors.New("HA control unconfirmed; verify register 4108 locally")

// Call only from the serialized LPC controller. Never retry an uncertain POST.
func (c *LimitClient) Command(operation string, watts plant.Watts) error {
	key, err := c.credential()
	if err != nil {
		return err
	}
	lease := c.lease
	switch operation {
	case "acquire":
		if lease != "" {
			return errControl
		}
		var id [16]byte
		rand.Read(id[:])
		lease = hex.EncodeToString(id[:])
	case "renew", "release":
		if lease == "" {
			return errControl
		}
	default:
		return errControl
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	send := func(method, nonce string, dst any) error {
		req, err := http.NewRequestWithContext(ctx, method, c.endpoint, nil)
		if err != nil {
			return errControl
		}
		req.Header.Set("X-IDM-Control-Key", key)
		if method == "POST" {
			value := strconv.FormatInt(int64(watts), 10)
			if operation == "release" {
				value = "release"
			}
			req.Header.Set("X-IDM-Limit-W", value)
			req.Header.Set("X-IDM-Lease", lease)
			req.Header.Set("X-IDM-Operation", operation)
			req.Header.Set("X-IDM-Nonce", nonce)
		}
		resp, err := c.client.Do(req)
		if err != nil {
			return errControl
		}
		defer resp.Body.Close()
		blob, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
		if resp.StatusCode != 200 || err != nil || len(blob) > 4096 || json.Unmarshal(blob, dst) != nil {
			return errControl
		}
		return nil
	}
	var challenge struct {
		Minimum  plant.Watts `json:"min_limit_w"`
		Protocol int         `json:"lease_protocol"`
		Nonce    string      `json:"nonce"`
		Watts    plant.Watts `json:"limit_w"`
		Seconds  int         `json:"lease_seconds"`
		Pending  *bool       `json:"release_pending"`
	}
	if send("GET", "", &challenge) != nil || challenge.Protocol != 1 || len(challenge.Nonce) != 43 || !idmEntryID.MatchString(challenge.Nonce) || challenge.Seconds != 300 || challenge.Pending == nil || (*challenge.Pending && operation != "release") || (challenge.Watts != watts && (challenge.Minimum < 1000 || watts < challenge.Minimum || watts > challenge.Watts || challenge.Watts > 20000)) {
		return errControl
	}
	var result struct {
		Operation string       `json:"operation"`
		Watts     *plant.Watts `json:"limit_w"`
		Seconds   int          `json:"lease_seconds"`
	}
	if send("POST", challenge.Nonce, &result) != nil || result.Operation != operation {
		return errControl
	}
	if operation == "release" {
		if result.Watts != nil || result.Seconds != 0 {
			return errControl
		}
		c.lease = ""
	} else {
		if result.Watts == nil || *result.Watts != watts || result.Seconds != 300 {
			return errControl
		}
		c.lease = lease
	}
	return nil
}
