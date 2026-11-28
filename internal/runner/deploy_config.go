package runner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/appconfig"
	"github.com/jk-magic-creations/launchway/internal/deploy/argocd"
)

// configDeliveries takes the application configuration the server wants in
// the clusters of this runner's targets and puts it there: a ConfigMap
// Launchway owns and, for the restart strategy, the settings' hash on the
// workload's pod template. The runner reports what the cluster holds
// afterwards, which is how the server knows about drift. It only calls out to
// the server (outbound only), and polls: configuration changes rarely.
func (d *DeployRunner) configDeliveries(ctx context.Context) {
	if d.Agent == nil {
		return
	}
	vl := d.vitals().loop("configuration")
	every := 10 * time.Second
	backoff := time.Second
	for ctx.Err() == nil {
		vl.beat()
		job, err := d.Client.TakeConfigJob(ctx, d.Info)
		vl.polled()
		wait := every
		switch {
		case err != nil:
			if ctx.Err() != nil {
				return
			}
			wait = backoff
			if strings.Contains(err.Error(), "no such API endpoint") {
				wait = 5 * time.Minute // a server that does not know configuration
			}
			d.Log.Warn("could not ask the server for configuration to deliver; retrying", "err", err, "in", wait)
			backoff = min(backoff*2, 30*time.Second)
		case job != nil:
			backoff = time.Second
			d.deliverConfig(ctx, job)
			continue // there may be more waiting
		default:
			backoff = time.Second
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
		}
	}
}

// deliverConfig makes one delivery and reports it. A cluster that could not be
// reached leaves the delivery to be taken again when its time runs out.
func (d *DeployRunner) deliverConfig(ctx context.Context, job *appconfig.Job) {
	log := d.Log.With("config", job.Project+"."+job.Service, "environment", job.Environment, "hash", job.Hash)
	if job.Observe {
		octx, cancel := context.WithTimeout(ctx, time.Minute)
		seen, err := d.Agent.ObserveConfig(octx, job)
		cancel()
		if err != nil {
			log.Warn("could not look at the configuration in the cluster", "err", err)
			return
		}
		rctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = d.Client.FinishConfigJob(rctx, d.Info, appconfig.Report{Project: job.Project, Service: job.Service, Environment: job.Environment, Zone: job.Zone, Hash: job.Hash, OK: true, Observed: seen, ObservedHash: appconfig.Hash(seen), Observe: true})
		return
	}
	actx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	result, observed, err := d.Agent.DeliverConfig(actx, job, func(f string, a ...any) { log.Info(fmt.Sprintf(f, a...)) })
	cancel()
	rep := appconfig.Report{Project: job.Project, Service: job.Service, Environment: job.Environment, Zone: job.Zone, Hash: job.Hash, OK: err == nil, Result: result, Observed: observed, ObservedHash: appconfig.Hash(observed)}
	if err != nil {
		if errors.Is(err, argocd.ErrUnavailable) {
			log.Warn("the cluster could not be reached; the delivery will be taken again", "err", err)
			return
		}
		rep.Result = err.Error()
		log.Warn("a configuration delivery failed", "err", err)
	}
	for i := 0; i < 5; i++ {
		rctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := d.Client.FinishConfigJob(rctx, d.Info, rep)
		cancel()
		if err == nil || strings.Contains(err.Error(), "changed meanwhile") {
			return
		}
		log.Warn("reporting a configuration delivery failed; retrying", "err", err)
		time.Sleep(time.Duration(i+1) * time.Second)
	}
}
