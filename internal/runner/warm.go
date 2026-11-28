package runner

import (
	"context"
	"time"

	"github.com/jk-magic-creations/launchway/internal/executor"
)

// warmLoop keeps what fast start asks for ready (docs/guide/fast-start.md): every so often it asks the server which
// images are worth keeping and hands them to the executor, which pulls them in the background, and lets the
// executor tend its idle pods. It does nothing unless the executor has fast start on. Images the Station's accept:
// section refuses are never passed on, and the pulls use the credentials a step would use, so the list can make
// the Station fetch only what one of its own steps could.
func (r *Runner) warmLoop(ctx context.Context) {
	w, ok := r.Exec.(executor.Warmer)
	if !ok || w.WarmEvery() <= 0 {
		return
	}
	told := false
	for {
		var refs []string
		if want, limit := w.WantsImageList(); want {
			list, err := r.Client.WarmImages(ctx, r.Info, limit)
			switch {
			case err != nil && ctx.Err() == nil && !told:
				// An older server does not have the call; the images of the steps this Station is given are still pulled when they run.
				r.Log.Info("could not ask the server which images to keep ready; will keep trying", "err", err)
				told = true
			case err == nil:
				told = false
				for _, img := range list {
					if r.Accept.Image(img.Ref) == "" {
						refs = append(refs, img.Ref)
					}
				}
			}
		}
		w.Warm(ctx, refs)
		select {
		case <-ctx.Done():
			return
		case <-time.After(w.WarmEvery()):
		}
	}
}
