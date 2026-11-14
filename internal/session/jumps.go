package session

import (
	"context"
	"fmt"
	"slices"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/sshconfig"
)

type jumpResolver struct {
	path    string
	active  [maxProxyHops]string
	servers []*config.Server
	depth   int
}

func resolveJumps(ctx context.Context, path string, references []string) ([]*config.Server, error) {
	if len(references) == 0 {
		return nil, nil
	}
	resolver := jumpResolver{path: path, servers: make([]*config.Server, 0, maxProxyHops)}
	if err := resolver.collect(ctx, references); err != nil {
		return nil, err
	}
	return resolver.servers, nil
}

func (r *jumpResolver) collect(ctx context.Context, references []string) error {
	if len(references) > maxProxyHops-len(r.servers) || r.depth >= maxProxyHops {
		return fmt.Errorf("session: ProxyJump supports at most %d total hops", maxProxyHops)
	}
	for index, reference := range references {
		if err := ctx.Err(); err != nil {
			return err
		}
		// ResolveJump applies explicit user/port overrides before static SSH
		// configuration expansion and enforces the same safety policy as Resolve.
		server, err := sshconfig.ResolveJump(ctx, r.path, reference)
		if err != nil {
			return fmt.Errorf("session: resolving ProxyJump %q: %w", reference, err)
		}
		if slices.Contains(r.active[:r.depth], server.ID) {
			return fmt.Errorf("session: ProxyJump configuration cycle at %q", reference)
		}
		// Explicit preceding jumps override a later hop's configured route,
		// just as an explicit OpenSSH jump chain does. The first hop still
		// uses its own configured route before joining the explicit chain.
		if index == 0 && len(server.ProxyJump) != 0 {
			r.active[r.depth] = server.ID
			r.depth++
			err = r.collect(ctx, server.ProxyJump)
			r.depth--
			if err != nil {
				return err
			}
		}
		if len(r.servers) >= maxProxyHops {
			return fmt.Errorf("session: ProxyJump supports at most %d total hops", maxProxyHops)
		}
		r.servers = append(r.servers, &server)
	}
	return nil
}
