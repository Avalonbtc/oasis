//go:build !linux

package agent

import (
	"context"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

type termSession struct{}

func (c *Client) openTerminal(_ context.Context, _ protocol.TermOpenPayload, _ func(context.Context, protocol.MsgType, string, any) error, _ ...func(context.Context, []byte) error) {
}
func (ts *termSession) write(_ []byte)   {}
func (ts *termSession) resize(_, _ int)  {}
func (ts *termSession) close()           {}
