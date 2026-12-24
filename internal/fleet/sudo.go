package fleet

import (
	"fmt"
	"strings"

	"github.com/oasis-ops/oasis/internal/domain"
)

// ValidateSudoPassword rejects control characters (CR/LF) that could inject shell commands over stdin.
func ValidateSudoPassword(pw string) error {
	if strings.ContainsAny(pw, "\r\n") {
		return domain.NewError(domain.ErrValidation, "sudo_password must not contain newline characters")
	}
	return nil
}

// WrapSudoCommand wraps cmd for execution as root without relying on brittle 5-minute sudo caches.
func WrapSudoCommand(username, cmd string, useSudoStdin bool) string {
	if username == "root" {
		return cmd
	}
	quoted := shellQuote(cmd)
	if useSudoStdin {
		return fmt.Sprintf("sudo -S -p '' -- sh -c %s", quoted)
	}
	return fmt.Sprintf("sudo -n -- sh -c %s", quoted)
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
