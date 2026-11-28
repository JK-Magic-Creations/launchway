package executor

// Fast start: keeping what a step needs ready before the step is given (docs/guide/fast-start.md).
//
// A Station that has warm.images on asks the server which images waiting steps and its pool use, and keeps them
// on its machine: a container engine pulls them in the background, the Kubernetes executor runs a short-lived pod
// for each, which makes the node pull the image. A Station that has warm.pods above zero also keeps that many
// idle step pods ready (see warmpods.go). Everything here is bounded, and everything is off unless the operator
// turns it on.

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/api/resource"
)

// WarmOptions are the fast-start settings of a Station (warm: in its configuration). The zero value turns
// everything off.
type WarmOptions struct {
	// Images keeps the images the server lists on this Station's machine: those that waiting steps need and those
	// its pool uses most. Default false.
	Images bool `yaml:"images"`
	// Interval is how often the Station asks for the list and tends what it keeps; default 30s, at least 5s.
	Interval string `yaml:"interval"`
	// MaxImages is the most images kept this way; default 20. When more are listed the least recently used of
	// those it warmed make room, and the images of steps that wait are never made room for by older ones.
	MaxImages int `yaml:"max_images"`
	// MaxBytes is the most disk the images this Station pulled may take, such as 20Gi. Only a container engine
	// can tell an image's size; the Kubernetes executor is bounded by MaxImages and by the node's own image
	// clean-up. Default 20Gi.
	MaxBytes string `yaml:"max_bytes"`
	// Pods is how many idle step pods the Kubernetes executor keeps ready for the step shapes used most (see
	// warmpods.go). Each holds the resources a step of that shape asks for while it waits. Default 0: none.
	Pods int `yaml:"pods"`
	// PodIdle is how long a warm pod may wait before it is replaced by a fresh one; default 30m.
	PodIdle string `yaml:"pod_idle"`
	// PodMaxMemory and PodMaxCPU are the most a step may ask for and still have a warm pod kept for it; defaults
	// 2Gi and 2.
	PodMaxMemory string `yaml:"pod_max_memory"`
	PodMaxCPU    string `yaml:"pod_max_cpu"`
	// Node, for the Kubernetes executor, is the name of the node the Station runs on, so that images are warmed
	// there; empty: the scheduler chooses, as for steps. The chart sets it from the pod's own node.
	Node string `yaml:"node"`
}

// warmPlan is WarmOptions with the defaults filled in and the values checked.
type warmPlan struct {
	Images       bool
	Every        time.Duration
	MaxImages    int
	MaxBytes     int64
	Pods         int
	PodIdle      time.Duration
	PodMaxMemory int64
	PodMaxCPU    int64 // milli-CPU
	Node         string
}

// On says whether anything of fast start is on.
func (o WarmOptions) On() bool { return o.Images || o.Pods > 0 }

// plan fills in defaults and checks the settings.
func (o WarmOptions) plan() (warmPlan, error) {
	p := warmPlan{Images: o.Images, Every: 30 * time.Second, MaxImages: 20, MaxBytes: 20 << 30, Pods: o.Pods,
		PodIdle: 30 * time.Minute, PodMaxMemory: 2 << 30, PodMaxCPU: 2000, Node: o.Node}
	if o.Pods < 0 || o.Pods > 50 {
		return p, fmt.Errorf("warm.pods %d is not between 0 and 50", o.Pods)
	}
	if o.MaxImages < 0 || o.MaxImages > 500 {
		return p, fmt.Errorf("warm.max_images %d is not between 0 and 500", o.MaxImages)
	}
	if o.MaxImages > 0 {
		p.MaxImages = o.MaxImages
	}
	for _, d := range []struct {
		name, text string
		to         *time.Duration
		min        time.Duration
	}{{"interval", o.Interval, &p.Every, 5 * time.Second}, {"pod_idle", o.PodIdle, &p.PodIdle, time.Minute}} {
		if d.text == "" {
			continue
		}
		v, err := time.ParseDuration(d.text)
		if err != nil || v < d.min {
			return p, fmt.Errorf("warm.%s %q is not a duration of at least %s", d.name, d.text, d.min)
		}
		*d.to = v
	}
	for _, q := range []struct {
		name, text string
		to         *int64
		milli      bool
	}{{"max_bytes", o.MaxBytes, &p.MaxBytes, false}, {"pod_max_memory", o.PodMaxMemory, &p.PodMaxMemory, false}, {"pod_max_cpu", o.PodMaxCPU, &p.PodMaxCPU, true}} {
		if q.text == "" {
			continue
		}
		v, err := resource.ParseQuantity(q.text)
		if err != nil || v.Sign() <= 0 {
			return p, fmt.Errorf("warm.%s %q is not a quantity such as 20Gi", q.name, q.text)
		}
		if q.milli {
			*q.to = v.MilliValue()
		} else {
			*q.to = v.Value()
		}
	}
	return p, nil
}

// Warmer is implemented by executors that can keep things ready for the steps they will be given. The Station
// calls Warm every WarmEvery with the images the server listed (none when only warm pods are on).
type Warmer interface {
	// WarmEvery says how often to call Warm; zero: fast start is off for this executor.
	WarmEvery() time.Duration
	// WantsImageList says whether to ask the server for the images worth keeping, and how many.
	WantsImageList() (want bool, limit int)
	// Warm keeps the listed images ready and tends the executor's other warm things. It returns quickly: what
	// takes time (a pull) goes on in the background, and a context that ends stops it.
	Warm(ctx context.Context, images []string)
}

// warmSet remembers the images this Station warmed, to bound them: at most max images and, where sizes are
// known, at most maxBytes, the least recently used going first. It does not pull or remove anything itself.
type warmSet struct {
	mu       sync.Mutex
	max      int
	maxBytes int64
	items    map[string]*warmItem
	now      func() time.Time
}

type warmItem struct {
	ref    string
	bytes  int64
	used   time.Time
	pulled bool // this Station pulled it, so it may remove it; an image that was there already is left alone
}

func newWarmSet(max int, maxBytes int64) *warmSet {
	return &warmSet{max: max, maxBytes: maxBytes, items: map[string]*warmItem{}, now: time.Now}
}

// touch notes that a step used the image, so that it is the last to go.
func (w *warmSet) touch(ref string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if it := w.items[ref]; it != nil {
		it.used = w.now()
	}
}

// has says whether the image is kept.
func (w *warmSet) has(ref string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.items[ref] != nil
}

// wanted takes the first max images of the list, in the order given (the most wanted first), and says which of
// them are not kept yet.
func (w *warmSet) wanted(list []string) (keep, missing []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	seen := map[string]bool{}
	for _, ref := range list {
		if ref == "" || seen[ref] {
			continue
		}
		seen[ref] = true
		if len(keep) >= w.max {
			break
		}
		keep = append(keep, ref)
		if w.items[ref] == nil {
			missing = append(missing, ref)
		}
	}
	return keep, missing
}

// add records an image that is now kept, with its size when known (0: not known), and returns the images to let
// go of to stay within the bounds: the least recently used, never one of those in protect, never the one added.
func (w *warmSet) add(ref string, bytes int64, pulled bool, protect []string) []*warmItem {
	w.mu.Lock()
	defer w.mu.Unlock()
	it := w.items[ref]
	if it == nil {
		it = &warmItem{ref: ref}
		w.items[ref] = it
	}
	it.bytes, it.used = bytes, w.now()
	it.pulled = it.pulled || pulled
	keep := map[string]bool{ref: true}
	for _, p := range protect {
		keep[p] = true
	}
	var out []*warmItem
	for {
		var total int64
		for _, x := range w.items {
			total += x.bytes
		}
		over := len(w.items) > w.max || (w.maxBytes > 0 && total > w.maxBytes)
		if !over {
			return out
		}
		var oldest *warmItem
		for _, x := range w.items {
			if keep[x.ref] {
				continue
			}
			if oldest == nil || x.used.Before(oldest.used) || (x.used.Equal(oldest.used) && x.ref < oldest.ref) {
				oldest = x
			}
		}
		if oldest == nil {
			return out // everything left is protected or just added
		}
		delete(w.items, oldest.ref)
		out = append(out, oldest)
	}
}

// forget drops an image from the set without saying it was removed.
func (w *warmSet) forget(ref string) {
	w.mu.Lock()
	delete(w.items, ref)
	w.mu.Unlock()
}

// refs lists the kept images, most recently used first.
func (w *warmSet) refs() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	items := make([]*warmItem, 0, len(w.items))
	for _, it := range w.items {
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool {
		if !items[i].used.Equal(items[j].used) {
			return items[i].used.After(items[j].used)
		}
		return items[i].ref < items[j].ref
	})
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.ref
	}
	return out
}
