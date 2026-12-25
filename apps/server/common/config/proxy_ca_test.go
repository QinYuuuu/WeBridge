package config

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestProxyCADiscovery(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WEBRIDGE_API_KEY", "key")
	t.Setenv("MCP_TOKEN", "token")
	t.Setenv("WEBRIDGE_PROXY_URL", "http://proxy:3128")
	t.Setenv("WEBRIDGE_PROXY_CA", "")
	check := func(want string) {
		t.Helper()
		cfg, err := Load()
		require.NoError(t, err)
		require.Equal(t, want, cfg.Network.ProxyCA)
	}
	check("")
	dir := filepath.Join(".webridge", "ca")
	require.NoError(t, os.MkdirAll(dir, 0700))
	touch := func(name string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), nil, 0600))
	}
	touch("README.txt")
	check("")
	touch("proxy.CER")
	check(filepath.Join(dir, "proxy.CER"))
	touch("other.crt")
	_, err := Load()
	require.ErrorContains(t, err, "multiple certificates")
	t.Setenv("WEBRIDGE_PROXY_URL", "")
	check("")
	t.Setenv("WEBRIDGE_PROXY_URL", "http://proxy:3128")
	require.NoError(t, os.WriteFile("config.toml", []byte("network.proxy_ca=''"), 0600))
	check("")
	require.NoError(t, os.WriteFile("config.toml", []byte("network.proxy_ca='proxy.pem'"), 0600))
	check("proxy.pem")
	t.Setenv("WEBRIDGE_PROXY_CA", "  another.der  ")
	check("another.der")
}

func TestReadProxyCA(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	now := time.Now()
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	issue := func() []byte {
		t.Helper()
		der, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, key)
		require.NoError(t, err)
		return der
	}
	der := issue()
	public := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	n := Network{ProxyCA: filepath.Join(t.TempDir(), "ca.crt")}
	_, err = n.ReadProxyCA()
	require.ErrorContains(t, err, "network.proxy_ca")
	for _, input := range [][]byte{der, public} {
		require.NoError(t, os.WriteFile(n.ProxyCA, input, 0600))
		value, err := n.ReadProxyCA()
		require.NoError(t, err)
		require.Equal(t, base64.StdEncoding.EncodeToString(der), value)
	}
	cert.NotAfter = now.Add(-time.Minute)
	expired := issue()
	cert.NotAfter, cert.IsCA = now.Add(time.Hour), false
	for _, bad := range [][]byte{
		nil, []byte("invalid"), expired, issue(), make([]byte, 16385),
		append(public, public...), append(public, []byte("-----BEGIN PRIVATE KEY-----\nprivate-data")...),
	} {
		require.NoError(t, os.WriteFile(n.ProxyCA, bad, 0600))
		value, err := n.ReadProxyCA()
		require.ErrorContains(t, err, "network.proxy_ca")
		require.NotContains(t, err.Error(), "private-data")
		require.Empty(t, value)
	}
}
