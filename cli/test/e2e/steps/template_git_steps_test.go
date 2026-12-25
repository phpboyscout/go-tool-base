package steps_test

import (
	"context"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"time"

	"github.com/cucumber/godog"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/server"
)

// templateGitServer serves one template repository over https, the only
// transport besides ssh that gtb clones a template source with.
//
// gtb takes no port in a source's address, so the scenario names a host and an
// https proxy leads it here.
type templateGitServer struct {
	http  *httptest.Server
	proxy *httptest.Server
	dir   string
}

// templateGitHost is a name httptest's certificate covers.
const templateGitHost = "example.com"

func initTemplateGitSteps(ctx *godog.ScenarioContext) {
	ctx.Step(`^a git server with a template repository providing a "([^"]*)" file$`, aGitServerWithATemplateRepository)
	ctx.Step(`^the template repository's "([^"]*)" file changes to "([^"]*)"$`, theTemplateRepositoryFileChanges)
	ctx.Step(`^the project is a git repository$`, theProjectIsAGitRepository)
	ctx.Step(`^I add the git template source as "([^"]*)"$`, iAddTheGitTemplateSource)
	ctx.Step(`^I add a git template source the server does not have$`, iAddAMissingGitTemplateSource)
	ctx.Step(`^the template cache is empty$`, theTemplateCacheIsEmpty)
	ctx.Step(`^no template clone is left in the temporary directory$`, noTemplateCloneIsLeft)
}

func aGitServerWithATemplateRepository(ctx context.Context, file string) error {
	w := getGeneratorWorld(ctx)

	dir, err := os.MkdirTemp("", "gtb-e2e-templates-*")
	if err != nil {
		return err
	}

	srv := &templateGitServer{dir: dir}
	w.templates = srv

	for _, sub := range []string{"repo", "tmp", "cache"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o750); err != nil {
			return err
		}
	}

	repo, err := git.PlainInit(srv.repoDir(), false)
	if err != nil {
		return err
	}

	if err := commitFile(srv.repoDir(), repo, file, "overlay for {{ .Name }}"); err != nil {
		return err
	}

	srv.http = httptest.NewTLSServer(serveUploadPack(repo))

	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.http.Certificate().Raw})
	srv.proxy = httptest.NewServer(tunnelTo(srv.http.Listener.Addr().String()))

	return os.WriteFile(srv.caFile(), cert, 0o600)
}

func theTemplateCacheIsEmpty(ctx context.Context) error {
	cache := filepath.Join(getGeneratorWorld(ctx).templates.dir, "cache")
	if err := os.RemoveAll(cache); err != nil {
		return err
	}

	return os.Mkdir(cache, 0o750)
}

func (s *templateGitServer) env() []string {
	return []string{
		"HTTPS_PROXY=" + s.proxy.URL,
		"SSL_CERT_FILE=" + s.caFile(),
		"TMPDIR=" + filepath.Join(s.dir, "tmp"),
		"XDG_CACHE_HOME=" + filepath.Join(s.dir, "cache"),
	}
}

func (s *templateGitServer) caFile() string { return filepath.Join(s.dir, "ca.pem") }

func (s *templateGitServer) repoDir() string { return filepath.Join(s.dir, "repo") }

func (s *templateGitServer) close() {
	if s.http != nil {
		s.http.Close()
	}

	if s.proxy != nil {
		s.proxy.Close()
	}

	_ = os.RemoveAll(s.dir)
}

// tunnelTo is an https proxy that sends templateGitHost to addr and every other
// host, such as the Go module proxy, where it asked to go.
func tunnelTo(addr string) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		target := r.Host
		if r.URL.Hostname() == templateGitHost {
			target = addr
		}

		upstream, err := (&net.Dialer{}).DialContext(r.Context(), "tcp", target)
		if err != nil {
			http.Error(rw, err.Error(), http.StatusBadGateway)

			return
		}

		defer func() { _ = upstream.Close() }()

		client, _, err := http.NewResponseController(rw).Hijack()
		if err != nil {
			return
		}

		defer func() { _ = client.Close() }()

		_, _ = io.WriteString(client, "HTTP/1.1 200 Connection established\r\n\r\n")

		done := make(chan struct{}, 2)

		go func() { _, _ = io.Copy(upstream, client); done <- struct{}{} }()
		go func() { _, _ = io.Copy(client, upstream); done <- struct{}{} }()

		<-done
	})
}

// uploadPack answers a fetch of /acme/templates.git, using go-git's own server
// so the suite needs no git binary.
type uploadPack struct {
	transport transport.Transport
	endpoint  *transport.Endpoint
}

func serveUploadPack(repo *git.Repository) http.Handler {
	endpoint := &transport.Endpoint{Path: "/acme/templates.git"}
	u := uploadPack{
		transport: server.NewServer(server.MapLoader{endpoint.String(): repo.Storer}),
		endpoint:  endpoint,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET "+endpoint.Path+"/info/refs", func(rw http.ResponseWriter, r *http.Request) {
		answerGit(rw, u.advertise(r.Context(), rw))
	})
	mux.HandleFunc("POST "+endpoint.Path+"/git-upload-pack", func(rw http.ResponseWriter, r *http.Request) {
		answerGit(rw, u.send(r.Context(), rw, r.Body))
	})

	return mux
}

func answerGit(rw http.ResponseWriter, err error) {
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
	}
}

func (u uploadPack) advertise(ctx context.Context, rw http.ResponseWriter) error {
	session, err := u.transport.NewUploadPackSession(u.endpoint, nil)
	if err != nil {
		return err
	}

	refs, err := session.AdvertisedReferencesContext(ctx)
	if err != nil {
		return err
	}

	refs.Prefix = [][]byte{[]byte("# service=git-upload-pack"), pktline.Flush}

	rw.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")

	return refs.Encode(rw)
}

func (u uploadPack) send(ctx context.Context, rw http.ResponseWriter, body io.Reader) error {
	session, err := u.transport.NewUploadPackSession(u.endpoint, nil)
	if err != nil {
		return err
	}

	req := packp.NewUploadPackRequest()
	if err := req.Decode(body); err != nil {
		return err
	}

	res, err := session.UploadPack(ctx, req)
	if err != nil {
		return err
	}

	rw.Header().Set("Content-Type", "application/x-git-upload-pack-result")

	return res.Encode(rw)
}

func commitFile(dir string, repo *git.Repository, file, content string) error {
	if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600); err != nil {
		return err
	}

	tree, err := repo.Worktree()
	if err != nil {
		return err
	}

	if _, err := tree.Add(file); err != nil {
		return err
	}

	_, err = tree.Commit("set "+file, &git.CommitOptions{
		Author: &object.Signature{Name: "t", Email: "t@example.test", When: time.Now()},
	})

	return err
}

func theTemplateRepositoryFileChanges(ctx context.Context, file, content string) error {
	dir := getGeneratorWorld(ctx).templates.repoDir()

	repo, err := git.PlainOpen(dir)
	if err != nil {
		return err
	}

	return commitFile(dir, repo, file, content)
}

func theProjectIsAGitRepository(ctx context.Context) error {
	w := getGeneratorWorld(ctx)

	repo, err := git.PlainInit(w.projectDir, false)
	if err != nil {
		return err
	}

	return commitFile(w.projectDir, repo, "NOTES.md", "the project's own history")
}

func iAddTheGitTemplateSource(ctx context.Context, name string) context.Context {
	return iRunGTBInTheProjectWith(ctx, "template add "+templateGitHost+"/acme/templates --name "+name)
}

func iAddAMissingGitTemplateSource(ctx context.Context) context.Context {
	return iRunGTBInTheProjectWith(ctx, "template add "+templateGitHost+"/acme/missing --name missing")
}

func noTemplateCloneIsLeft(ctx context.Context) error {
	left, err := filepath.Glob(filepath.Join(getGeneratorWorld(ctx).templates.dir, "tmp", "gtb-template-clone-*"))
	if err != nil {
		return err
	}

	if len(left) > 0 {
		return fmt.Errorf("left behind: %v", left)
	}

	return nil
}
