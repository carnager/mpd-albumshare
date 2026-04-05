package albumshare

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

var ErrSelectionCanceled = errors.New("selection canceled")

type SelectorMode string

const (
	SelectorAuto SelectorMode = "auto"
	SelectorRofi SelectorMode = "rofi"
	SelectorFZF  SelectorMode = "fzf"
)

func ParseSelectorMode(raw string) (SelectorMode, error) {
	mode := SelectorMode(strings.ToLower(strings.TrimSpace(raw)))
	switch mode {
	case "", SelectorAuto:
		return SelectorAuto, nil
	case SelectorRofi:
		return SelectorRofi, nil
	case SelectorFZF:
		return SelectorFZF, nil
	default:
		return "", fmt.Errorf("unsupported selector %q (expected auto, rofi, or fzf)", raw)
	}
}

func ChooseItem(title string, items []string, requested SelectorMode) (string, error) {
	mode := resolveSelectorMode(requested)

	switch mode {
	case SelectorRofi:
		value, err := chooseWithRofi(title, items)
		if err == nil || requested != SelectorAuto {
			return value, err
		}
		if isCommandMissing(err) {
			return chooseWithFZF(title, items)
		}
		return "", err
	case SelectorFZF:
		return chooseWithFZF(title, items)
	default:
		return "", fmt.Errorf("unsupported selector mode %q", mode)
	}
}

func resolveSelectorMode(requested SelectorMode) SelectorMode {
	if requested == SelectorRofi || requested == SelectorFZF {
		return requested
	}
	if hasGraphicalDisplay() {
		return SelectorRofi
	}
	return SelectorFZF
}

func hasGraphicalDisplay() bool {
	return strings.TrimSpace(os.Getenv("DISPLAY")) != "" || strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != ""
}

func chooseWithRofi(title string, items []string) (string, error) {
	return runSelectionCommand(
		exec.Command("rofi", "-dmenu", "-i", "-p", title),
		strings.Join(items, "\n"),
	)
}

func chooseWithFZF(title string, items []string) (string, error) {
	prompt := title + "> "
	return runSelectionCommand(
		exec.Command("fzf", "--prompt", prompt),
		strings.Join(items, "\n"),
	)
}

func runSelectionCommand(cmd *exec.Cmd, input string) (string, error) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	cmd.Stdin = strings.NewReader(input)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err == nil {
		return strings.TrimSpace(stdout.String()), nil
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		switch exitErr.ExitCode() {
		case 1, 130:
			return "", ErrSelectionCanceled
		}
	}

	if stderr.Len() > 0 {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return "", err
}

func isCommandMissing(err error) bool {
	var execErr *exec.Error
	return errors.As(err, &execErr) && execErr.Err == exec.ErrNotFound
}
