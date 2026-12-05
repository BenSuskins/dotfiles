package macoslinks

import (
	"context"
	"errors"
	"net/url"
	"os/exec"
	"strings"

	"github.com/BenSuskins/dotfiles/programs/repos/rexplugin"
)

// Actions opens web links and copies them to the macOS pasteboard.
type Actions struct{}

func (Actions) Copy(ctx context.Context, item rexplugin.Item) error {
	address, err := webAddress(item.URL)
	if err != nil {
		return err
	}
	title := strings.Join(strings.Fields(item.Title), " ")
	command := exec.CommandContext(ctx, "/usr/bin/pbcopy")
	command.Stdin = strings.NewReader(title + "\n" + address)
	return command.Run()
}

func (Actions) Open(ctx context.Context, item rexplugin.Item) error {
	address, err := webAddress(item.URL)
	if err != nil {
		return err
	}
	return exec.CommandContext(ctx, "/usr/bin/open", address).Run()
}

func webAddress(raw string) (string, error) {
	address, err := url.Parse(raw)
	if err != nil || address.Hostname() == "" || (address.Scheme != "http" && address.Scheme != "https") {
		return "", errors.New("this item has no valid web link")
	}
	return address.String(), nil
}
