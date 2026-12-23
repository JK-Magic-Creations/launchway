package git

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// sealerOf is what the module uses of the kernel's sealer (Kit.Sealer): it seals into the columns the manifest declared and opens from
// them, in a unit of work. It is the kernel's own type seen through the two methods used, so the module names no kernel part off its surface.
type sealerOf interface {
	SealIn(ctx context.Context, u *work.Unit, table, column string, row uuid.UUID, plaintext []byte) ([]byte, error)
	OpenIn(ctx context.Context, u *work.Unit, table, column string, row uuid.UUID, stored []byte) ([]byte, error)
	// WarmIn reads the Organization's keys into memory, so that what follows in the unit seals and opens without a call to the key service.
	WarmIn(ctx context.Context, u *work.Unit) error
}

// signalSender is what the module uses of the kernel's signals (Kit.Signals): it sends a signal of its own in a unit of work.
type signalSender interface {
	Send(ctx context.Context, u *work.Unit, signal string, id uuid.UUID, payload any) error
}

// The bounds the tables keep, by the checks of the migration: a setting above them is refused, so the tables never refuse what
// the module accepted.
const (
	nameBound   = 100
	branchBound = 200
)

// Config holds the limits of the module, each a setting with a default. Until the kernel serves the values of a module's
// settings per Organization, they are set for the whole installation when the module is made (Module.Config).
type Config struct {
	// CloneBase is the address clients reach the server's own Git at, with the prefix of the address if the server answers at one, such as
	// "https://git.example.com" or "https://example.com/git"; a repository is read from CloneBase/<organization>/<repository>. Empty when the
	// server does not know it, and then nothing can be linked to a repository of it.
	CloneBase string
	// SSHAddress is the host, with its port when that is not 22, at which clients reach the server's Git over SSH, such as "git.example.com"
	// or "ssh.example.com:2222": the address a repository is cloned from over SSH is made of it. Empty when the server offers no Git over SSH
	// or has not been told the name people reach it by, and then a repository has no SSH clone address: a name is never guessed.
	SSHAddress string
	// MaxNameLength is the longest name of a repository or a Git server, in bytes (a name is ASCII); at most 100.
	MaxNameLength int
	// MaxBranchLength is the longest default branch, in bytes; at most 200.
	MaxBranchLength int
	// EraseBatch is how many rows of each table one call of the erasure of an Organization removes.
	EraseBatch int32
	// EraseDiskBatch is how many repositories of an Organization one call of its erasure removes from disk.
	EraseDiskBatch int
	// ReconcilePage is how many repository records one job of the disk reconciler compares with the disk.
	ReconcilePage int32
	// PullSettleBudget is the most time one run of the job that reads the history for the revisions of pull requests spends on Git in all, whatever
	// the number of revisions it holds: what it did not reach stays pending for the next run. From a millisecond to a minute; the default is 30 seconds.
	PullSettleBudget time.Duration
	// PullReadLimit is the longest one Git command of a read may run in the Git role that answers the module's reads (its Browse.Timeout; the
	// server's role keeps the default of 10 seconds, which is this one's). It must be less than PullSettleBudget: a run that has the whole of the
	// budget for one read could spend it on a revision that cannot be read, and leave the others for a run that does the same. The default is
	// 10 seconds.
	PullReadLimit time.Duration
	// OldNameDays is how many days an old name of a renamed repository keeps leading to it and stays reserved; zero keeps it
	// until it is released.
	OldNameDays int
	// MaxMirrors is the most push mirrors one repository has.
	MaxMirrors int
	// MirrorBackoff is how long a push mirror waits after its first failed push; each failure in a row doubles it, up to
	// MirrorBackoffMax.
	MirrorBackoff, MirrorBackoffMax time.Duration
	// MirrorSourceURL is the address a Station reads a repository from to push it to a mirror: the public address of this installation's Git
	// transport, in the form CheckGitAddress holds, as CloneBase is, with the prefix of the address if the server answers at one
	// ("https://git.example.com" or "https://example.com/git"). The repository is read at it as /{organization}/{repository}.git.
	// Empty means no mirror can be pushed: a Station is told there is no source.
	MirrorSourceURL string
	// The Station reads with a credential made for the push it holds: one repository, that item, read only, ending with the item
	// (stations.Units.MintReadIn). No credential is configured or stored for it.
}

// DefaultConfig is the Config of a module made with none.
func DefaultConfig() Config {
	return Config{MaxNameLength: nameBound, MaxBranchLength: branchBound, EraseBatch: 500, EraseDiskBatch: 64, ReconcilePage: 200, OldNameDays: 0,
		MaxMirrors: 16, MirrorBackoff: 30 * time.Second, MirrorBackoffMax: time.Hour, PullSettleBudget: 30 * time.Second, PullReadLimit: 10 * time.Second}
}

// withDefaults is the Config with the default of every limit left at zero; OldNameDays has zero as its default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.MaxNameLength == 0 {
		c.MaxNameLength = d.MaxNameLength
	}
	if c.MaxBranchLength == 0 {
		c.MaxBranchLength = d.MaxBranchLength
	}
	if c.EraseBatch == 0 {
		c.EraseBatch = d.EraseBatch
	}
	if c.ReconcilePage == 0 {
		c.ReconcilePage = d.ReconcilePage
	}
	if c.EraseDiskBatch == 0 {
		c.EraseDiskBatch = d.EraseDiskBatch
	}
	if c.MaxMirrors == 0 {
		c.MaxMirrors = d.MaxMirrors
	}
	if c.PullSettleBudget == 0 {
		c.PullSettleBudget = d.PullSettleBudget
	}
	if c.PullReadLimit == 0 {
		c.PullReadLimit = d.PullReadLimit
	}
	if c.MirrorBackoff == 0 {
		c.MirrorBackoff = d.MirrorBackoff
	}
	if c.MirrorBackoffMax == 0 {
		c.MirrorBackoffMax = d.MirrorBackoffMax
	}
	return c
}

func (c Config) check() error {
	var errs []error
	if c.MaxNameLength < 1 || c.MaxNameLength > nameBound {
		errs = append(errs, fmt.Errorf("git: MaxNameLength is between 1 and %d, not %d", nameBound, c.MaxNameLength))
	}
	if c.MaxBranchLength < 1 || c.MaxBranchLength > branchBound {
		errs = append(errs, fmt.Errorf("git: MaxBranchLength is between 1 and %d, not %d", branchBound, c.MaxBranchLength))
	}
	if c.EraseBatch < 1 {
		errs = append(errs, fmt.Errorf("git: EraseBatch is at least 1, not %d", c.EraseBatch))
	}
	if c.ReconcilePage < 1 || c.ReconcilePage > 1000 {
		errs = append(errs, fmt.Errorf("git: ReconcilePage is from 1 to 1000, not %d", c.ReconcilePage))
	}
	if c.EraseDiskBatch < 1 {
		errs = append(errs, fmt.Errorf("git: EraseDiskBatch is at least 1, not %d", c.EraseDiskBatch))
	}
	if c.OldNameDays < 0 {
		errs = append(errs, fmt.Errorf("git: OldNameDays is zero (never) or more, not %d", c.OldNameDays))
	}
	if err := checkAddresses(c); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(append(errs, checkBackgroundWork(c))...)
}

// checkBackgroundWork checks the settings of the work the module does after a request: the read of pull requests and the push mirrors.
func checkBackgroundWork(c Config) error {
	var errs []error
	if c.PullSettleBudget < time.Millisecond || c.PullSettleBudget > time.Minute {
		errs = append(errs, fmt.Errorf("git: PullSettleBudget is from a millisecond to a minute, not %v", c.PullSettleBudget))
	}
	if c.PullReadLimit <= 0 || c.PullReadLimit >= c.PullSettleBudget {
		errs = append(errs, fmt.Errorf("git: PullReadLimit (%v) is more than zero and less than PullSettleBudget (%v): a read of one revision may not use up a whole run", c.PullReadLimit, c.PullSettleBudget))
	}
	if c.MaxMirrors < 1 || c.MaxMirrors > 64 {
		errs = append(errs, fmt.Errorf("git: MaxMirrors is from 1 to 64, not %d", c.MaxMirrors))
	}
	if c.MirrorBackoff < time.Second || c.MirrorBackoffMax < c.MirrorBackoff {
		errs = append(errs, fmt.Errorf("git: MirrorBackoff is at least a second and no more than MirrorBackoffMax, not %v of %v", c.MirrorBackoff, c.MirrorBackoffMax))
	}
	return errors.Join(errs...)
}

// Hosting is the module's work on repositories and Git servers, held to its Config.
type Hosting struct {
	cfg Config
	// disk and jobs are set when the module keeps repositories on disk (Module.Disk); a Hosting made with New alone keeps records only.
	disk Disk
	jobs Queue
	// recordsOnly lets a repository of the platform's Git server be made with no disk (the tests of the records ask for it).
	recordsOnly bool
	// heldByPeer says another server of the cell has the disk and answers this one (Module.Peer).
	heldByPeer bool
	log        *slog.Logger
	// signals sends the signals the module declares (SignalRefUpdated); nil when the server gave the module no queue.
	signals signalSender
	// stations queues the Station items of push mirrors; nil for a Hosting that keeps records only, whose mirrors stay due.
	stations *stations.Units
	// secretsReach says which refs the secrets of a pipeline may be used on and are given on (Module.SecretsReach).
	secretsReach SecretsReach
	// browse is a Browser given directly, which the tests of the read operations use; the server gives one through the DiskLink.
	browse Browser
	// sealer seals the descriptions of pull requests; nil for a Hosting made with New alone.
	sealer sealerOf
	// settings reads the limits an Organization may set; nil for a Hosting made with New alone, which has none.
	settings settingsReader
	// maintainer says whether the actor of a unit holds the permission of a maintainer of repositories (git.pull_admin); nil means nobody does,
	// so a question that cannot be asked is answered no.
	maintainer func(ctx context.Context, u *work.Unit) (bool, error)
	// holds says whether an actor holds a permission now in the Organization with the slug. It is asked once the unit of the request is over,
	// when the question may take a connection of its own. Nil means it cannot be asked.
	holds func(ctx context.Context, who entry.Actor, organization, permission string) (bool, error)
	// register holds the places of repositories in Projects, and mayPlace says whether the actor of a unit may make one in a
	// Project they name; nil means nobody may.
	register register
	mayPlace func(ctx context.Context, u *work.Unit) (bool, error)
	// may says whether the actor of an open unit holds a permission, asked in that unit. Nil means it cannot be asked.
	may func(ctx context.Context, u *work.Unit, permission string) (bool, error)
	// memberHolds says whether a member, who need not be the actor of the open unit, holds a permission. Nil means it cannot be asked.
	memberHolds func(ctx context.Context, u *work.Unit, member uuid.UUID, permission string) (bool, error)
}

// New makes the module's work with the Config, the defaults filling what it leaves at zero, and refuses a Config whose limits are
// beyond what the tables keep or below zero.
func New(cfg Config) (*Hosting, error) {
	cfg = cfg.withDefaults()
	if err := cfg.check(); err != nil {
		return nil, err
	}
	return &Hosting{cfg: cfg}, nil
}

// NewOnDisk is New for a Hosting that keeps the repositories of the platform's Git server on the disk, which it makes and removes by
// jobs it adds to queue: what the module is given when the server starts it with a disk. A Hosting made with New alone keeps no
// disk, and refuses to create a repository on the platform's Git server.
func NewOnDisk(cfg Config, disk Disk, queue Queue) (*Hosting, error) {
	if disk == nil || queue == nil {
		return nil, errors.New("git: a Hosting that keeps a disk needs the disk and the queue of its jobs")
	}
	h, err := New(cfg)
	if err != nil {
		return nil, err
	}
	h.disk, h.jobs = disk, queue
	return h, nil
}

// Config is the Config the module works with, defaults included.
func (h *Hosting) Config() Config { return h.cfg }

// ValidName says whether a name of a repository or a Git server is allowed, and what is wrong with it when it is not.
func (h *Hosting) ValidName(s string) error { return validName(s, h.cfg.MaxNameLength) }

// ValidBranch says whether a default branch is allowed, and what is wrong with it when it is not.
func (h *Hosting) ValidBranch(s string) error { return validBranch(s, h.cfg.MaxBranchLength) }

// checkAddresses holds the address clients reach the server's Git at and the address a Station reads from to the form of a Git address.
func checkAddresses(c Config) error {
	var errs []error
	if c.CloneBase != "" {
		if err := CheckGitAddress(c.CloneBase); err != nil {
			errs = append(errs, fmt.Errorf("git: CloneBase (-git-public-url) %w", err))
		}
	}
	if c.SSHAddress != "" {
		if err := CheckSSHAddress(c.SSHAddress); err != nil {
			errs = append(errs, fmt.Errorf("git: SSHAddress (-git-ssh-public-address) %w", err))
		}
	}
	if c.MirrorSourceURL != "" {
		if err := CheckGitAddress(c.MirrorSourceURL); err != nil {
			errs = append(errs, fmt.Errorf("git: MirrorSourceURL %w", err))
		}
	}
	return errors.Join(errs...)
}

// MaxGitAddress is the longest address of an installation's Git, in bytes, as long as the address of a mirror the trail keeps.
const MaxGitAddress = 256

// CheckGitAddress holds the address of an installation's Git (the form CloneBase and MirrorSourceURL take) to one rule: https, a host,
// no user part, no query, no fragment, and an optional path prefix of clean segments ("https://example.com/git"), with no dot
// segment, no empty segment, no escape and no slash at the end of a prefix, in lower case "https", at most MaxGitAddress bytes, no IPv6 zone, no host of non-ASCII characters and no empty port. A bare "/" is the same as no prefix.
func CheckGitAddress(raw string) error {
	bad := fmt.Errorf("is an https address with a host and at most a clean path prefix, not %q", raw)
	if len(raw) > MaxGitAddress || !strings.HasPrefix(raw, "https://") || strings.Contains(raw, "#") {
		return bad
	}
	u, err := url.Parse(raw)
	if err != nil || !plainHost(u) || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return bad
	}
	if u.Path == "" || u.Path == "/" {
		return nil
	}
	if u.RawPath != "" || strings.ContainsAny(u.Path, "\\%") || !cleanPrefix(u.Path) {
		return bad
	}
	return nil
}

// plainHost says the host is a name of ASCII letters, digits, dots and hyphens, or an IPv6 literal with no zone, and that a colon
// that is there is followed by a port: a zone id ("fe80::1%eth0") names a link of the machine that reads it, a name of other characters is
// one that may look like another, and an empty port ("host:") is a mistake that would otherwise be read as none.
func plainHost(u *url.URL) bool {
	if u.Hostname() == "" {
		return false
	}
	if strings.HasSuffix(u.Host, ":") || strings.Contains(u.Host, "%") {
		return false
	}
	for i := 0; i < len(u.Hostname()); i++ {
		if u.Hostname()[i] >= 0x80 {
			return false
		}
	}
	return true
}

// cleanPrefix says whether a path is "/" and segments with a name each, no dot segment, no control or space character, and no slash at
// its end.
func cleanPrefix(p string) bool {
	if !strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") {
		return false
	}
	for _, seg := range strings.Split(p[1:], "/") {
		if seg == "" || seg == "." || seg == ".." || strings.ContainsFunc(seg, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
			return false
		}
	}
	return true
}
