//go:build !linux

package agent

import (
	"context"
	"fmt"
)

func defaultOCRunCmd(_ context.Context, name string, _ ...string) (string, error) {
	return "", fmt.Errorf("OC command %q is only supported on Linux", name)
}
