package input

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	chatOpenSettle = 200 * time.Millisecond
	// chatSubmitSettle separates the last typed rune from the submit Enter.
	// D2R processes chat text on frame boundaries (~40 ms at 25 fps); an Enter
	// that arrives within a few milliseconds of the last rune can be dropped,
	// leaving the chat input open so later gameplay keys (e.g. the town-walk
	// force-move key) are typed into the chat box instead of moving.
	chatSubmitSettle = 250 * time.Millisecond
	// chatCloseSettle gives D2R time to close the chat input and return focus
	// to gameplay before the controller accepts the next key.
	chatCloseSettle = 600 * time.Millisecond
)

type runeSender interface {
	TypeRune(r rune) error
}

// SendChatCommand opens D2R chat, types an allowlisted command, and submits it.
// The only accepted command is `/players 1` through `/players 8`. Chat text uses
// layout-mapped virtual keys, not Unicode, because D2R ignores `KEYEVENTF_UNICODE`.
// While the command is typed, the bound window's IME conversion is suspended and
// then restored: an active Chinese input method would otherwise intercept the raw
// virtual keys into a pinyin composition window, the submit Enter would only
// commit the composition, and the open chat box would swallow all later
// gameplay keys instead of moving the character.
func (c *Controller) SendChatCommand(command string) error {
	if err := validateOfflinePlayersCommand(command); err != nil {
		return err
	}
	return c.withGameplayAction(func() error {
		hwnd := c.boundWindowHandle()
		if state, suspended := suspendIME(hwnd); suspended {
			defer resumeIME(hwnd, state)
			c.log.Info("chat input suspended IME conversion", "hwnd", fmt.Sprintf("0x%X", hwnd))
		}
		if err := c.pressKey("enter", "chat_open"); err != nil {
			return err
		}
		c.timings.sleep(chatOpenSettle)
		if err := c.typeText(command, "chat_body"); err != nil {
			return err
		}
		c.timings.sleep(chatSubmitSettle)
		if err := c.pressKey("enter", "chat_send"); err != nil {
			return err
		}
		c.timings.sleep(chatCloseSettle)
		return nil
	})
}

func validateOfflinePlayersCommand(command string) error {
	switch command {
	case "/players 1", "/players 2", "/players 3", "/players 4",
		"/players 5", "/players 6", "/players 7", "/players 8":
		return nil
	default:
		return fmt.Errorf("chat command %q: %w", command, ErrInvalidKey)
	}
}

func (c *Controller) typeText(text, reason string) error {
	if err := c.actionGuard("keyboard", "type", reason, "text", text); err != nil {
		return err
	}
	sender, ok := c.keys.(runeSender)
	if !ok {
		return fmt.Errorf("type text: %w", ErrUnsupportedPlatform)
	}
	if err := validateTypeText(text); err != nil {
		return err
	}

	c.keyMu.Lock()
	defer c.keyMu.Unlock()

	for _, r := range text {
		delay := c.timings.delay(c.keyboard.KeyDelayMsMin, c.keyboard.KeyDelayMsMax)
		c.log.Debug("input rune down", "rune", string(r))
		if err := sender.TypeRune(r); err != nil {
			return err
		}
		c.timings.sleep(delay)
	}
	c.logAllowedAction("keyboard", "type", reason, "text", text)
	return nil
}

func validateTypeText(text string) error {
	if text == "" || !utf8.ValidString(text) {
		return fmt.Errorf("type text: %w", ErrInvalidKey)
	}
	for _, r := range text {
		if r == '/' || r == ' ' || unicode.IsLetter(r) && r <= unicode.MaxASCII || unicode.IsDigit(r) && r <= unicode.MaxASCII {
			continue
		}
		return fmt.Errorf("type text %q: %w", text, ErrInvalidKey)
	}
	if strings.Contains(text, "\n") || strings.Contains(text, "\r") {
		return fmt.Errorf("type text: %w", ErrInvalidKey)
	}
	return nil
}
