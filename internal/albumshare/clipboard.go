package albumshare

import (
	"errors"
	"sync"

	"golang.design/x/clipboard"
)

var (
	clipboardOnce sync.Once
	clipboardErr  error
)

func CopyToClipboard(text string) error {
	clipboardOnce.Do(func() {
		clipboardErr = clipboard.Init()
	})
	if clipboardErr != nil {
		return clipboardErr
	}
	if text == "" {
		return errors.New("clipboard text is empty")
	}
	clipboard.Write(clipboard.FmtText, []byte(text))
	return nil
}
