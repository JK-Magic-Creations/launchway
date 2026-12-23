package git

import (
	"context"
	"errors"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

// The settings that hold how many repositories an Organization makes, each with a default an Organization may change.
const (
	SettingMaxRepositories  = "repositories_max"
	SettingCreatesPerMinute = "repositories_per_minute"
)

var (
	// ErrLimit means the Organization holds as many repositories as it may.
	ErrLimit = errors.New("git: the limit of repositories is reached")
	// ErrTooFast means the Organization made as many repositories in the last minute as it may.
	ErrTooFast = errors.New("git: repositories are being made too fast")
)

type settingsReader interface {
	Int(ctx context.Context, u *work.Unit, name string) (int64, error)
}

// roomForOne refuses a new repository of an Organization that holds its limit, or has just made as many as a minute allows. It
// counts without locking, so requests made at the same moment can pass the limit by their number. A Hosting with no settings (the
// tests of the records) has no limit.
func (h *Hosting) roomForOne(ctx context.Context, u *work.Unit) error {
	if h.settings == nil {
		return nil
	}
	most, err := h.settings.Int(ctx, u, SettingMaxRepositories)
	if err != nil {
		return err
	}
	rate, err := h.settings.Int(ctx, u, SettingCreatesPerMinute)
	if err != nil {
		return err
	}
	held, err := gitdb.New(u.Tx()).CountRepositoriesMade(ctx, u.Organization())
	if err != nil {
		return err
	}
	switch {
	case held.Live >= most:
		return refuse(ErrLimit, "this Organization holds as many repositories as it may: remove one, or raise the setting")
	case held.LastMinute >= rate:
		return refuse(ErrTooFast, "this Organization has made as many repositories as it may in a minute: try again shortly")
	}
	return nil
}
