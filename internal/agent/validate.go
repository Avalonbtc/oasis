package agent

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	validInstanceNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	validVersionNameRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)
	validSHA256Re       = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func isValidInstanceName(s string) bool {
	if s == "" || s == "." || s == ".." || strings.Contains(s, "..") {
		return false
	}
	return validInstanceNameRe.MatchString(s)
}

func isValidVersionName(s string) bool {
	if s == "" || s == "." || s == ".." || strings.Contains(s, "..") {
		return false
	}
	return validVersionNameRe.MatchString(s)
}

func isValidSHA256(s string) bool {
	return validSHA256Re.MatchString(s)
}

func ensurePathWithin(baseDir, target string) (string, error) {
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(absBase, absTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("path %q escapes base directory %q", target, baseDir)
	}
	return absTarget, nil
}
