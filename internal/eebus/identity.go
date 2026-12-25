package eebus

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"

	"github.com/enbility/ship-go/cert"
)

func loadIdentity(path, id string) (tls.Certificate, error) {
	info, err := os.Stat(path)
	if err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return tls.Certificate{}, errors.New("SHIP identity must be a private regular file (0600)")
		}
		return tls.LoadX509KeyPair(path, path)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return tls.Certificate{}, err
	}

	identity, err := cert.CreateCertificate("EEBUS Bridge", "Xerolux", "DE", id)
	if err != nil {
		return tls.Certificate{}, err
	}
	key, err := x509.MarshalPKCS8PrivateKey(identity.PrivateKey)
	if err != nil {
		return tls.Certificate{}, err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".ship-identity-*")
	if err != nil {
		return tls.Certificate{}, err
	}
	defer os.Remove(file.Name())
	writeErr := errors.Join(
		pem.Encode(file, &pem.Block{Type: "CERTIFICATE", Bytes: identity.Certificate[0]}),
		pem.Encode(file, &pem.Block{Type: "PRIVATE KEY", Bytes: key}),
		file.Sync(),
		file.Close(),
	)
	if writeErr != nil {
		return tls.Certificate{}, writeErr
	}
	if err := os.Link(file.Name(), path); err != nil {
		if errors.Is(err, os.ErrExist) {
			return loadIdentity(path, id)
		}
		return tls.Certificate{}, err
	}
	return identity, nil
}
