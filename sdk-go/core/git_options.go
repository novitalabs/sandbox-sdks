package core

import (
	"context"
	"strings"
)

// GitInitOpts extends initialization without changing Init's existing signature.
type GitInitOpts struct {
	GitRequestOpts
	Bare          bool
	InitialBranch string
}

func (g *Git) InitWithOptions(ctx context.Context, path string, opts *GitInitOpts) error {
	if opts == nil {
		opts = &GitInitOpts{}
	}
	args := []string{"init"}
	if opts.Bare {
		args = append(args, "--bare")
	}
	if opts.InitialBranch != "" {
		args = append(args, "--initial-branch", shellQuote(opts.InitialBranch))
	}
	args = append(args, "--", shellQuote(path))
	_, err := g.run(ctx, args, opts.GitRequestOpts, "")
	return err
}

// GitRemoteAddOpts controls fetching and replacing existing remote URLs.
type GitRemoteAddOpts struct {
	GitRequestOpts
	Fetch     bool
	Overwrite bool
}

func (g *Git) RemoteAddWithOptions(ctx context.Context, name, remoteURL string, opts *GitRemoteAddOpts) error {
	if opts == nil {
		opts = &GitRemoteAddOpts{}
	}
	if opts.Overwrite {
		// Enumerate remotes so unrelated command errors cannot be mistaken for absence.
		out, err := g.run(ctx, []string{"remote"}, opts.GitRequestOpts, "")
		if err != nil {
			return err
		}
		for _, remote := range strings.Fields(out) {
			if remote == name {
				if err := g.RemoteSetURL(ctx, name, remoteURL, "", &opts.GitRequestOpts); err != nil {
					return err
				}
				if opts.Fetch {
					_, err = g.run(ctx, []string{"fetch", "--", shellQuote(name)}, opts.GitRequestOpts, "")
				}
				return err
			}
		}
	}
	args := []string{"remote", "add"}
	if opts.Fetch {
		args = append(args, "-f")
	}
	args = append(args, "--", shellQuote(name), shellQuote(remoteURL))
	_, err := g.run(ctx, args, opts.GitRequestOpts, "")
	return err
}
