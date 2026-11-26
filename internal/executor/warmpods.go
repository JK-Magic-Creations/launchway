package executor

import "context"

// warmPool is the idle step pods a Station keeps ready (filled in by the warm pods change).
type warmPool struct{}

func newWarmPool(warmPlan) *warmPool { return &warmPool{} }

func (k *Kubernetes) tendWarmPods(context.Context) {}
