package config

import (
	"bytes"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Only discover certificates for proxied Workers when proxy_ca was omitted.
// An explicit empty setting opts out, even if the directory contains a CA.
func defaultProxyCA() (string, error) {
	dir := filepath.Join(".webridge", "ca")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("network.proxy_ca: %w", err)
	}
	var path string
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		switch strings.ToLower(filepath.Ext(entry.Name())) {
		case ".crt", ".cer", ".pem", ".der":
			if path != "" {
				return "", errors.New("multiple certificates in .webridge/ca, set network.proxy_ca to one file")
			}
			path = filepath.Join(dir, entry.Name())
		}
	}
	return path, nil
}

// ReadProxyCA returns only the DER certificate, encoded for a single CLI
// argument. Neither the host path nor other file contents enter the instance.
func (n Network) ReadProxyCA() (string, error) {
	if n.ProxyCA == "" {
		return "", nil
	}
	f, err := os.Open(n.ProxyCA)
	if err != nil {
		return "", fmt.Errorf("network.proxy_ca: %w", err)
	}
	defer f.Close()
	// Leave room for other arguments in the Windows process command line.
	const limit = 16 * 1024
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return "", fmt.Errorf("network.proxy_ca: %w", err)
	}
	if len(data) > limit {
		return "", errors.New("network.proxy_ca: certificate exceeds 16 KiB")
	}
	if trimmed := bytes.TrimSpace(data); bytes.HasPrefix(trimmed, []byte("-----BEGIN")) {
		block, rest := pem.Decode(trimmed)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 ||
			len(bytes.TrimSpace(rest)) != 0 || bytes.Count(trimmed, []byte("-----BEGIN")) != 1 {
			return "", errors.New("network.proxy_ca: expected a single PEM CA certificate without a private key")
		}
		data = block.Bytes
	}
	cert, err := x509.ParseCertificate(data)
	if err != nil || !cert.IsCA || (cert.KeyUsage != 0 && cert.KeyUsage&x509.KeyUsageCertSign == 0) {
		return "", errors.New("network.proxy_ca: expected a CA certificate in PEM or DER format")
	}
	if now := time.Now(); now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
		return "", errors.New("network.proxy_ca: certificate is expired or not yet valid")
	}
	return base64.StdEncoding.EncodeToString(cert.Raw), nil
}
