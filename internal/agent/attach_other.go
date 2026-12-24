//go:build !linux

package agent

import "context"

// StartLocalSocket is a no-op outside Linux.
func StartLocalSocket(_ context.Context, _ string, _ *Supervisor) error {
	return nil
}
