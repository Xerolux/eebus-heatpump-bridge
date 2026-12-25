package homeassistant

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"
)

func clientTLS(cfg IDMConfig) (*tls.Config, error) {
	conf := &tls.Config{MinVersion: tls.VersionTLS12}
	if cfg.CA != "" {
		data, err := os.ReadFile(cfg.CA)
		roots := x509.NewCertPool()
		if err != nil || !roots.AppendCertsFromPEM(data) {
			return nil, errors.New("invalid server CA")
		}
		conf.RootCAs = roots
	}
	if cfg.Cert != "" || cfg.Private != "" {
		load := func(_ *tls.CertificateRequestInfo) (*tls.Certificate, error) {
			info, err := os.Lstat(cfg.Private)
			if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
				return nil, errors.New("invalid private client key permissions")
			}
			cert, err := tls.LoadX509KeyPair(cfg.Cert, cfg.Private)
			if err != nil {
				return nil, errors.New("invalid client identity")
			}
			return &cert, nil
		}
		if _, err := load(nil); err != nil {
			return nil, err
		}
		conf.GetClientCertificate = load
	}
	return conf, nil
}

func (o *Observer) report() string {
	if o.StatusFile == "" {
		return ""
	}
	info, err := os.Lstat(o.StatusFile)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 2048 {
		return ""
	}
	f, err := os.Open(o.StatusFile)
	if err != nil {
		return ""
	}
	defer f.Close()
	var row struct {
		At         time.Time `json:"observed_at"`
		State      string    `json:"state"`
		Comparison string    `json:"comparison"`
		Beat       time.Time `json:"last_heartbeat"`
		Cap        *int64    `json:"effective_cap_w"`
	}
	if json.NewDecoder(io.LimitReader(f, 2048)).Decode(&row) != nil || row.At.IsZero() || len(row.State) > 32 || len(row.Comparison) > 32 {
		return ""
	}
	data, _ := json.Marshal(map[string]any{"at": row.At.Unix(), "state": row.State, "comparison": row.Comparison, "beat": max(0, row.Beat.Unix()), "watts": row.Cap})
	return string(data)
}
