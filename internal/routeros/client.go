// Package routeros adapts the RouterOS client to a deadline-bound probe.
package routeros

import (
	"context"
	"errors"
	"net"
	"strings"

	api "github.com/go-routeros/routeros/v3"
)

type Record = map[string]string

type Client struct {
	api  *api.Client
	stop func() bool
}

func Dial(ctx context.Context, address string) (*Client, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	client, err := api.NewClient(conn)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	// The library's synchronous command path does not observe context cancellation.
	// Close the socket on cancellation, including while logging in or writing.
	return &Client{api: client, stop: context.AfterFunc(ctx, func() { _ = conn.Close() })}, nil
}
func (c *Client) Close() error                          { c.stop(); return c.api.Close() }
func (c *Client) Login(username, password string) error { return c.api.Login(username, password) }
func (c *Client) Query(words ...string) ([]Record, error) {
	reply, err := c.api.Run(words...)
	if err != nil {
		return nil, err
	}
	rows := make([]Record, 0, len(reply.Re))
	for _, row := range reply.Re {
		rows = append(rows, row.Map)
	}
	return rows, nil
}
func Unsupported(err error) bool {
	var device *api.DeviceError
	return errors.As(err, &device) && strings.Contains(device.Sentence.Map["message"], "no such command")
}
func DeviceError(err error) bool {
	var device *api.DeviceError
	return errors.As(err, &device)
}
