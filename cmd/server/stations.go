package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// poolSignals is the database's channel between the servers of the cell (data.Pool.Signal and Listen) as the notifier of the
// Stations' queue takes it.
type poolSignals struct {
	pool *data.Pool
	log  *slog.Logger
}

func (p poolSignals) Signal(ctx context.Context, text string) error {
	return p.pool.Signal(ctx, stations.NotifyChannel, text)
}

func (p poolSignals) Listen(ctx context.Context, heard func(text string), listening func()) error {
	return p.pool.Listen(ctx, stations.NotifyChannel, data.Listening{
		Heard: heard, Listening: listening,
		Lost: func(err error) {
			p.log.LogAttrs(ctx, slog.LevelWarn, "the listener of the Stations' work signals lost its connection; it listens again", slog.Any("error", err))
		},
	})
}

// stationItemJobs are what the kernel's two jobs of the queue of station items are made from: the queue, the job queue the lost items
// are handed on through, the kinds of job a lost item of each kind goes to (module.Set.LostHandlers), and how often both run.
type stationItemJobs struct {
	queue   *stations.Queue
	enqueue stations.Enqueuer
	lost    map[string]string
	every   time.Duration
}

// stationParts are what a server of the cell has of the Stations: the queue of station items, the registry of Stations waiting on
// this server for work, and the notifier between the servers.
type stationParts struct {
	queue    *stations.Queue
	units    *stations.Units
	waiters  *stations.Waiters
	notifier *stations.Notifier
	// objects are the objects Stations write for the items they hold, kept through the blob part.
	objects *stations.Objects
}

// newStationParts makes them. An item queued on this server wakes the Stations waiting here once its transaction has committed
// (the queue's after-commit wake), and is told to the other servers by the notifier. moduleKinds are the kinds of item the modules
// declare (module.Set.ItemKinds), and limits the settings of the installation; the units the modules are handed check them, and access.HoldStation holds each Station.
func newStationParts(pool *data.Pool, clk clock.Clock, log *slog.Logger, rec *records.Recorder, svc stations.BlobParts, set *module.Set, keys *crypt.Service, limits stations.Limits) (stationParts, error) {
	waiters := stations.NewWaiters(stations.WaitLimits{})
	notifier, err := stations.NewNotifier(poolSignals{pool: pool, log: log}, waiters, stations.NotifyLimits{}, func(err error) {
		log.Warn("a signal of work queued for Stations could not be sent; the waiting Stations find it at their next sweep", slog.Any("error", err))
	})
	if err != nil {
		return stationParts{}, fmt.Errorf("the Stations' notifier: %w", err)
	}
	queue, err := stations.New(stations.Config{Clock: clk, Recorder: rec, ModuleKinds: set.ItemKinds(), Keys: keys, Limits: limits, Wake: func(org, pool uuid.UUID, labels []string) {
		waiters.Wake(org, pool, labels)
		notifier.Queued(org, pool, labels)
	}})
	if err != nil {
		return stationParts{}, fmt.Errorf("the queue of station items: %w", err)
	}
	objects, err := newStationObjects(clk, svc, set)
	if err != nil {
		return stationParts{}, err
	}
	return stationParts{queue: queue, units: queue.Units(access.HoldStation), waiters: waiters, notifier: notifier, objects: objects}, nil
}

// run starts what the Stations' queue runs on every server: the notifier's hearing of the other servers' signals and its sending of
// this server's, and the sweep of the waiters. They end with life; the function returned waits for them.
func (sp stationParts) run(life context.Context, pacer wait.Pacer) func(context.Context) error {
	tasks := []*spawn.Task{
		spawn.Go(life, "stations-hear", sp.notifier.Hear),
		spawn.Go(life, "stations-send", func(ctx context.Context) error { return sp.notifier.Send(ctx, pacer) }),
		spawn.Go(life, "stations-sweep", func(ctx context.Context) error { return sp.waiters.Run(ctx, pacer) }),
	}
	return func(grace context.Context) error {
		var err error
		for _, t := range tasks {
			if werr := t.Wait(grace); werr != nil && !errors.Is(werr, context.Canceled) {
				err = errors.Join(err, werr)
			}
		}
		return err
	}
}

// newStationObjects makes the objects Stations write for the items they hold: what the modules declare (module.Set.ItemWrites), kept
// through the blob part, each bounded by the module's own setting for the Organization.
func newStationObjects(clk clock.Clock, parts stations.BlobParts, set *module.Set) (*stations.Objects, error) {
	writes := map[string]map[string]stations.Write{}
	for kind, byName := range set.ItemWrites() {
		writes[kind] = map[string]stations.Write{}
		for name, w := range byName {
			writes[kind][name] = stations.Write{
				Module: w.Module, Name: name, BlobKind: w.BlobKind, Growing: w.Growing,
				MaxBytes: func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (int64, error) {
					return set.IntIn(ctx, tx, scope, w.Module, w.MaxBytesSetting)
				},
			}
		}
	}
	objects, err := stations.NewObjects(stations.ObjectsConfig{Blob: parts, Writes: writes, Clock: clk})
	if err != nil {
		return nil, fmt.Errorf("the objects of Stations: %w", err)
	}
	return objects, nil
}
