package installscript_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	apiHost   = "gitlab.com"
	storeHost = "store.test"
	fakeToken = "a-secret-token"
)

// received is a request that reached a host, and the token it carried.
type received struct{ host, path, token string }

// fakeHosts answers as gitlab.com and as the asset store, behind a proxy that
// sends every host to it, so the unmodified scripts make real requests.
type fakeHosts struct {
	proxyURL, caFile string

	mu       sync.Mutex
	requests []received
}

func (e *fakeHosts) seen() []received {
	e.mu.Lock()
	defer e.mu.Unlock()

	return append([]received(nil), e.requests...)
}

func newFakeHosts(t *testing.T, files map[string][]byte) *fakeHosts {
	t.Helper()

	cert, ca := hostCertificate(t)
	e := &fakeHosts{caFile: filepath.Join(t.TempDir(), "ca.pem")}
	require.NoError(t, os.WriteFile(e.caFile, ca, 0o600))

	hosts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.mu.Lock()
		e.requests = append(e.requests, received{r.Host, r.URL.Path, r.Header.Get("PRIVATE-TOKEN")})
		e.mu.Unlock()

		switch name := path.Base(r.URL.Path); {
		case r.Host == apiHost && name == "latest":
			http.Redirect(w, r, "https://"+apiHost+"/api/v4/projects/1/releases/v1.2.3", http.StatusFound)
		case r.Host == apiHost:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(files["release.json"])
		default:
			_, _ = w.Write(files[name])
		}
	}))
	hosts.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	hosts.StartTLS()
	t.Cleanup(hosts.Close)

	proxy := httptest.NewServer(tunnelTo(hosts.Listener.Addr().String()))
	t.Cleanup(proxy.Close)
	e.proxyURL = proxy.URL

	return e
}

func tunnelTo(addr string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hijacker, ok := w.(http.Hijacker)
		if r.Method != http.MethodConnect || !ok {
			http.Error(w, "only CONNECT", http.StatusMethodNotAllowed)

			return
		}

		upstream, err := (&net.Dialer{}).DialContext(r.Context(), "tcp", addr)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)

			return
		}

		w.WriteHeader(http.StatusOK)

		client, buffered, err := hijacker.Hijack()
		if err != nil {
			_ = upstream.Close()

			return
		}

		go func() {
			// The server may already have read the start of what the client sent.
			_, _ = io.Copy(upstream, buffered)
			_ = upstream.Close()
		}()

		_, _ = io.Copy(client, upstream)
		_ = client.Close()
	}
}

// hostCertificate is a server certificate for both hosts, and the authority
// that signed it.
func hostCertificate(t *testing.T) (tls.Certificate, []byte) {
	t.Helper()

	issue := func(template, parent *x509.Certificate, signer *ecdsa.PrivateKey) (*x509.Certificate, *ecdsa.PrivateKey) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		require.NoError(t, err)

		if signer == nil {
			parent, signer = template, key
		}

		template.NotBefore, template.NotAfter = time.Now().Add(-time.Hour), time.Now().Add(time.Hour)

		der, err := x509.CreateCertificate(rand.Reader, template, parent, &key.PublicKey, signer)
		require.NoError(t, err)

		cert, err := x509.ParseCertificate(der)
		require.NoError(t, err)

		return cert, key
	}

	ca, caKey := issue(&x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "install script test authority"},
		KeyUsage:     x509.KeyUsageCertSign, BasicConstraintsValid: true, IsCA: true,
	}, nil, nil)

	leaf, key := issue(&x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: apiHost},
		DNSNames:     []string{apiHost, storeHost},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}, ca, caKey)

	return tls.Certificate{Certificate: [][]byte{leaf.Raw}, PrivateKey: key},
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.Raw})
}

func TestInstallScripts_SendTheTokenToTheAPIOnly(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		needs     []string
		script    func() *exec.Cmd
		asset     string
		inArchive string
		installed string
	}{
		"shell": {
			needs:  []string{"bash", "curl", "jq", "tar"},
			script: func() *exec.Cmd { return exec.Command("bash", "../../docs/install.sh") },
			asset:  assetName, inArchive: "gtb", installed: "home/.local/bin/gtb",
		},
		"PowerShell": {
			needs: []string{"pwsh", "tar"},
			script: func() *exec.Cmd {
				return exec.Command("pwsh", "-NoProfile", "-NonInteractive", "-File", "../../docs/install.ps1")
			},
			asset: "gtb_Windows_x86_64.tar.gz", inArchive: "gtb.exe", installed: "local/Programs/gtb/gtb.exe",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for _, tool := range tc.needs {
				if _, err := exec.LookPath(tool); err != nil {
					t.Skipf("%s is not installed", tool)
				}
			}

			archive := archiveOf(t, tc.inArchive, "the released gtb")
			sum := sha256.Sum256(archive)
			hosts := newFakeHosts(t, map[string][]byte{
				"release.json":  fmt.Appendf(nil, `{"assets":{"links":[%s,%s]}}`, link(tc.asset), link("checksums.txt")),
				"checksums.txt": []byte(hex.EncodeToString(sum[:]) + "  " + tc.asset + "\n"),
				tc.asset:        archive,
			})

			root, bin := t.TempDir(), t.TempDir()
			for _, dir := range []string{"home", "local", "tmp"} {
				require.NoError(t, os.Mkdir(filepath.Join(root, dir), 0o700))
			}

			require.NoError(t, os.WriteFile(filepath.Join(bin, "uname"), []byte(fakeUname), 0o755))

			cmd := tc.script()
			cmd.Env = append(os.Environ(),
				"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
				"LOCALAPPDATA="+filepath.Join(root, "local"),
				"XDG_CACHE_HOME="+filepath.Join(root, "tmp"),
				"TMPDIR="+filepath.Join(root, "tmp"),
				"PROCESSOR_ARCHITECTURE=AMD64",
				"GTB_NON_INTERACTIVE=true",
				"GITLAB_TOKEN="+fakeToken,
				"HTTPS_PROXY="+hosts.proxyURL, "https_proxy="+hosts.proxyURL, "NO_PROXY=", "no_proxy=",
				"SSL_CERT_FILE="+hosts.caFile, "CURL_CA_BUNDLE="+hosts.caFile,
			)

			// A version manager's pwsh needs the real home, and install.ps1
			// writes nothing there.
			if name == "shell" {
				cmd.Env = append(cmd.Env, "HOME="+filepath.Join(root, "home"))
			}

			out, err := cmd.CombinedOutput()
			require.NoError(t, err, string(out))
			assert.FileExists(t, filepath.Join(root, tc.installed))

			tokens := map[string][]string{}
			for _, r := range hosts.seen() {
				tokens[r.host] = append(tokens[r.host], r.token)
			}

			assert.Equal(t, map[string][]string{
				apiHost:   {fakeToken, fakeToken},
				storeHost: {"", ""},
			}, tokens, "the lookup and its redirect carry the token, and no download does")
		})
	}
}

// unwrapped undoes the colours and the line wrapping PowerShell adds to an error.
func unwrapped(out string) string {
	plain := regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(out, "")

	return regexp.MustCompile(`\s*\n\s*\|\s*`).ReplaceAllString(plain, " ")
}

func TestInstallPowerShell_InstallsOnlyTheReleasedArchive(t *testing.T) {
	t.Parallel()

	for _, tool := range []string{"pwsh", "tar"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}

	const asset = "gtb_Windows_x86_64.tar.gz"

	archive := archiveOf(t, "gtb.exe", "the released gtb")
	sum := sha256.Sum256(archive)
	checksums := hex.EncodeToString(sum[:]) + "  " + asset + "\n"
	both := link(asset) + "," + link("checksums.txt")

	for name, tc := range map[string]struct {
		links, checksums string
		served           []byte
		refusal          string
	}{
		"another archive in its place": {both, checksums, archiveOf(t, "gtb.exe", "another gtb"), "is not the released"},
		"an archive not in the list":   {both, "00  other.tar.gz\n", archive, "do not list"},
		"a release with no checksums":  {link(asset), checksums, archive, "has no checksums.txt"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			hosts := newFakeHosts(t, map[string][]byte{
				"release.json":  []byte(`{"assets":{"links":[` + tc.links + `]}}`),
				"checksums.txt": []byte(tc.checksums),
				asset:           tc.served,
			})

			root := t.TempDir()
			for _, dir := range []string{"local", "tmp"} {
				require.NoError(t, os.Mkdir(filepath.Join(root, dir), 0o700))
			}

			cmd := exec.Command("pwsh", "-NoProfile", "-NonInteractive", "-File", "../../docs/install.ps1")
			cmd.Env = append(os.Environ(),
				"LOCALAPPDATA="+filepath.Join(root, "local"),
				"XDG_CACHE_HOME="+filepath.Join(root, "tmp"),
				"TMPDIR="+filepath.Join(root, "tmp"),
				"PROCESSOR_ARCHITECTURE=AMD64",
				"GTB_NON_INTERACTIVE=true",
				"GITLAB_TOKEN="+fakeToken,
				"HTTPS_PROXY="+hosts.proxyURL, "https_proxy="+hosts.proxyURL, "NO_PROXY=", "no_proxy=",
				"SSL_CERT_FILE="+hosts.caFile,
			)

			out, err := cmd.CombinedOutput()
			require.Error(t, err, "the install stops")
			assert.Contains(t, unwrapped(string(out)), tc.refusal)
			assert.NoFileExists(t, filepath.Join(root, "local/Programs/gtb/gtb.exe"))
		})
	}
}
