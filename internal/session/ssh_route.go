package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/omniviewdev/systems-console/internal/config"
)

const maxProxyHops = 4

type sshHop struct {
	server *config.Server
	config *ssh.ClientConfig
}

type sshRoute struct {
	root      net.Conn
	closeErr  error
	hops      []sshHop
	clients   []*ssh.Client
	channels  []net.Conn
	closeOnce sync.Once
}

func (r *sshRoute) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if network != "tcp" {
		return nil, fmt.Errorf("session: SSH routing requires tcp: %w", os.ErrInvalid)
	}
	firstAddress := address
	if len(r.hops) != 0 {
		firstAddress = serverAddress(r.hops[0].server)
	}
	raw, err := (&net.Dialer{Timeout: bootstrapTimeout}).DialContext(ctx, network, firstAddress)
	if err != nil {
		return nil, err
	}
	r.root = raw
	// Closing the native socket, rather than only a channel, interrupts both
	// SSH key exchange and unanswered direct-tcpip channel-open requests.
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	defer stop()
	deadline := time.Now().Add(bootstrapTimeout)
	if limit, ok := ctx.Deadline(); ok && limit.Before(deadline) {
		deadline = limit
	}
	if err = raw.SetDeadline(deadline); err != nil {
		return nil, errors.Join(err, r.Close())
	}
	connection := raw
	for index := range r.hops {
		connection, err = r.dialHop(ctx, connection, index, address)
		if err != nil {
			return nil, errors.Join(err, r.Close())
		}
	}
	if err = ctx.Err(); err != nil {
		return nil, errors.Join(err, r.Close())
	}
	if err = raw.SetDeadline(time.Time{}); err != nil {
		return nil, errors.Join(err, r.Close())
	}
	return &routeConnection{Conn: connection, route: r}, nil
}

func (r *sshRoute) dialHop(ctx context.Context, connection net.Conn, index int, target string) (net.Conn, error) {
	hop := &r.hops[index]
	address := serverAddress(hop.server)
	transport, channels, requests, err := ssh.NewClientConn(connection, address, hop.config)
	if err != nil {
		return nil, routeError(ctx, hop.server.Name, "authenticating", err)
	}
	client := ssh.NewClient(transport, channels, requests)
	r.clients = append(r.clients, client)
	next := target
	if index+1 < len(r.hops) {
		next = serverAddress(r.hops[index+1].server)
	}
	// Use the synchronous API. Its native socket cancellation guard above
	// removes the otherwise abandoned DialContext channel-open goroutine.
	forwarded, err := client.Dial("tcp", next)
	if err != nil {
		return nil, routeError(ctx, hop.server.Name, "opening next SSH channel", err)
	}
	r.channels = append(r.channels, forwarded)
	return forwarded, nil
}

func (r *sshRoute) Close() error {
	r.closeOnce.Do(func() {
		// Close root first: channel Close can itself block on an SSH write.
		if r.root != nil {
			r.closeErr = errors.Join(r.closeErr, transportCloseError(r.root.Close()))
		}
		for _, channel := range slices.Backward(r.channels) {
			r.closeErr = errors.Join(r.closeErr, transportCloseError(channel.Close()))
		}
		for _, client := range slices.Backward(r.clients) {
			r.closeErr = errors.Join(r.closeErr, transportCloseError(client.Close()))
		}
	})
	return r.closeErr
}

type routeConnection struct {
	net.Conn

	route *sshRoute
}

func (c *routeConnection) Close() error { return c.route.Close() }

func serverAddress(server *config.Server) string {
	return net.JoinHostPort(server.Host, strconv.FormatUint(uint64(server.Port), 10))
}

func routeError(ctx context.Context, name, operation string, cause error) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("session: ProxyJump %q %s: %w", name, operation, err)
	}
	return fmt.Errorf("session: ProxyJump %q %s: %w", name, operation, cause)
}

func transportCloseError(err error) error {
	if errors.Is(err, net.ErrClosed) || errors.Is(err, os.ErrClosed) || errors.Is(err, io.EOF) {
		return nil
	}
	return err
}
