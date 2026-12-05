package albumshare

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// CopyToClipboard writes text to the system clipboard.
//
// It shells out to an external clipboard tool (wl-copy on Wayland, xclip/xsel
// on X11) rather than owning the selection in-process. CLI clipboard libraries
// make the running process the selection owner and serve paste requests on
// demand; that data vanishes the instant a short-lived CLI exits. wl-copy and
// xclip both fork a background process that keeps the selection alive after we
// return, so the copy actually survives.
func CopyToClipboard(text string) error {
	if text == "" {
		return errors.New("clipboard text is empty")
	}

	cmd, err := clipboardCommand()
	if err != nil {
		return err
	}

	// Pass text on stdin and leave the child's stdout/stderr at /dev/null (nil).
	// Crucially we do NOT attach os/exec pipes to the child: wl-copy forks a
	// daemon that inherits its fds and holds them open for the life of the
	// selection, so any inherited pipe would make Wait block until that daemon
	// dies. /dev/null sidesteps that entirely.
	cmd.Stdin = strings.NewReader(text)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %v", cmd.Path, err)
	}
	return nil
}

func clipboardCommand() (*exec.Cmd, error) {
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if path, err := exec.LookPath("wl-copy"); err == nil {
			return exec.Command(path), nil
		}
	}
	if path, err := exec.LookPath("xclip"); err == nil {
		return exec.Command(path, "-selection", "clipboard"), nil
	}
	if path, err := exec.LookPath("xsel"); err == nil {
		return exec.Command(path, "--clipboard", "--input"), nil
	}
	if path, err := exec.LookPath("wl-copy"); err == nil {
		return exec.Command(path), nil
	}
	return nil, errors.New("no clipboard tool found (install wl-copy, xclip, or xsel)")
}
