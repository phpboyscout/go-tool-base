package generator

// The production git template-source clone, wired on top of pkg/vcs/repo so a
// git source reuses the exact provider-aware clone/auth path the rest of GTB
// uses (resolveForge, <forge>.auth/<forge>.ssh, vcs.ResolveToken, non-fatal
// public clone) — no second auth path. The fetch is inert: go-git's
// PlainClone runs no hooks and no filter/smudge, and submodules are not
// recursed (WithRecurseSubmodules is deliberately not passed).

import (
	"context"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/repo"

	gtbrepo "gitlab.com/phpboyscout/go-tool-base/pkg/vcs/repo"
)

// EnableRealTemplateClone wires the production provider-aware git clone for
// custom template sources. Call this on a Generator before resolving git
// sources in production paths; tests inject a fake via withTemplateClone
// instead. Returns the Generator for chaining.
func (g *Generator) EnableRealTemplateClone() *Generator {
	g.cloneTemplate = g.realCloneTemplate

	return g
}

// realCloneTemplate clones a git template source into req.TargetDir at req.Ref
// using the provider-aware auth resolved from the tool's forge config, then
// resolves and checks out the concrete commit, returning the resolved SHA.
func (g *Generator) realCloneTemplate(req cloneRequest) (cloneResult, error) {
	r, err := gtbrepo.NewRepoFromProps(g.props)
	if err != nil {
		return cloneResult{}, errors.Wrap(err, "failed to initialise template repo auth")
	}

	// Every branch and tag, because a ref may be either and a pinned commit may
	// be on any of them. Submodules are NOT recursed (inert fetch).
	//
	// context.Background(): the template clone carried no context before the
	// go/repo API added a ctx parameter; Background preserves that behaviour.
	if _, _, err := r.Clone(context.Background(), req.URL, req.TargetDir); err != nil {
		return cloneResult{}, errors.Wrap(err, "failed to clone template source")
	}

	sha, err := resolveAndCheckout(r, req)
	if err != nil {
		return cloneResult{}, err
	}

	return cloneResult{ResolvedSHA: sha}, nil
}

// resolveAndCheckout checks out the request's pinned commit, or the commit its
// ref (branch/tag/commit, or "" for HEAD) resolves to, and returns the hex SHA.
func resolveAndCheckout(r *repo.Repo, req cloneRequest) (string, error) {
	var sha string

	err := r.WithRepo(func(gr *git.Repository) error {
		hash, resolveErr := resolveRequest(gr, req)
		if resolveErr != nil {
			return resolveErr
		}

		sha = hash.String()

		return nil
	})
	if err != nil {
		return "", err
	}

	if checkoutErr := r.CheckoutCommit(plumbing.NewHash(sha)); checkoutErr != nil {
		return "", errors.Wrapf(checkoutErr, "failed to check out resolved commit %s", sha)
	}

	return sha, nil
}

func resolveRequest(gr *git.Repository, req cloneRequest) (plumbing.Hash, error) {
	if req.Commit == "" {
		return resolveRevisionHash(gr, req.Ref)
	}

	return commitByID(gr, req.Commit)
}

// commitByID is the commit a full object id names, on its own or through an
// annotated tag. It never reads the id as a branch or tag name.
func commitByID(gr *git.Repository, id string) (plumbing.Hash, error) {
	hash := plumbing.NewHash(id)

	if tag, err := gr.TagObject(hash); err == nil {
		hash = tag.Target
	}

	commit, err := gr.CommitObject(hash)
	if err != nil {
		return plumbing.ZeroHash, errors.Wrapf(err, "the template source has no commit %s", id)
	}

	return commit.Hash, nil
}

// resolveRevisionHash resolves ref to a commit hash. An empty ref resolves
// HEAD (the default branch the clone landed on).
func resolveRevisionHash(gr *git.Repository, ref string) (plumbing.Hash, error) {
	if ref == "" {
		head, err := gr.Head()
		if err != nil {
			return plumbing.ZeroHash, errors.Wrap(err, "failed to resolve template HEAD")
		}

		return head.Hash(), nil
	}

	if plumbing.IsHash(ref) {
		return commitByID(gr, ref)
	}

	// A clone has a local branch for the default one only.
	hash, err := gr.ResolveRevision(plumbing.Revision("refs/remotes/origin/" + ref))
	if err != nil {
		hash, err = gr.ResolveRevision(plumbing.Revision(ref))
	}

	if err != nil {
		return plumbing.ZeroHash, errors.Wrapf(err, "failed to resolve template ref %q", ref)
	}

	return *hash, nil
}
