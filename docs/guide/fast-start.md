# Fast start

A step should start the moment a Station takes it. Stations are long-running and wait for work, so there is no
agent to start up. What is left is the time to get the step's image and, on Kubernetes, its pod. Fast start
removes that time with three settings, each off unless you turn it on, and one rule for the holding pattern that is off until you turn it on for a pool.

The aim: a push has its first step running in under 10 seconds at the 95th percentile when a Station has room, and
in under 2 seconds when what the step needs is already warm.

## Keep images ready

With `warm.images: true` a Station asks the server every `warm.interval` (30 seconds) which images are worth
keeping, and keeps them on its machine. The server lists, in this order:

1. the images of steps in the holding pattern, waiting for a Station,
2. the images of steps that wait for other steps of a Sortie that is going,
3. the images that steps of the Station's pool used most lately (the server counts them in memory, so a restart
   starts the count again).

The Station never pulls more than it is allowed to:

| Where | How it keeps an image | Bound |
|---|---|---|
| Podman or Docker | pulls it in the background, one at a time | `warm.max_images` (20) and `warm.max_bytes` (20Gi); when over, the least recently used image the Station pulled itself is removed. An image that was already there is never removed |
| Kubernetes | makes a short-lived pod that does nothing, so that the node pulls the image, and deletes it when it ends | `warm.max_images`; at most two such pods at a time; the node's own image clean-up frees the disk. An image is asked for again after six hours, and one that cannot be pulled is left alone for 15 minutes |

Nothing here can pull what a step could not. The pull pod is made as a step's pod is: the same security context,
the same pull secrets, node selector and priority class. A Podman or Docker Station uses the engine's own
credentials, as steps do. Images the Station's `accept:` section refuses are never kept. The list names images,
never credentials.

Cost: disk on the Station's machine, and Depot traffic for images that might not be used. Turn it on for
Stations whose steps use a small set of images.

## Keep idle step pods ready (Kubernetes)

With `warm.pods: N` the Kubernetes executor keeps up to N running pods, one for each kind of step it ran most
lately, in turn. A kind of step is the whole pod spec, so the pod waits with the image pulled, the volumes made
and the containers running.

A step runs in a warm pod only when the pod it would get and the warm pod are the same in every field: image,
container name, requests and limits, security context, user entry, volumes, service account, pull secrets, node
selector and priority class. If any differs, if the step has services, or if it is a custom step with a sandbox,
the step gets its own pod as it always did, and the log does not say a warm pod was used.

Isolation does not change. A warm pod is claimed by one step, which gets the workspace copied in and runs
in it; when the step ends the pod is deleted. It is never used by a second step. A pod made to replace it is
started in the background. A warm pod that waits longer than `warm.pod_idle` (30 minutes) is replaced, and pods
a Station made before it restarted are deleted.

Cost: each warm pod holds the CPU and memory its steps ask for, and counts against the step namespace's quota, for
as long as it waits. A step that asks for more than `warm.pod_max_memory` (2Gi) or `warm.pod_max_cpu` (2) is never
kept warm. The Station's role needs the rights it already has (create, get, list, delete and patch on pods, and
exec).

## The release lane

Steps that a person is waiting for go first:

- A step is on the **release lane** when it Launches, returns to base or acts on a rollout, belongs to a deployment, or
  needs an approval or one of those steps directly. (There is no release step yet; when there is, it is on the
  lane too.)
- A Ramp (ramp; `runner_pools` in the settings) with `release_first: true` gives a step on the lane in the holding pattern to a Station before a
  build step. It is off unless you turn it on for the pool. So that builds cannot starve, a build step that has
  waited longer than `queues.release_first_max_wait` (2 minutes) counts as urgent too, and steps that count are
  given out oldest first.
- With `kubernetes.urgent_priority_class_name`, the pods of steps on the lane get a higher PriorityClass than
  build pods, so the scheduler places them first and evicts them last. The chart can make both classes:
  `runner.kubernetes.priorityClasses.create: true` makes `launchway-builds` (value -100, used as
  `priorityClassName`) and `launchway-releases` (value -10, used as `urgentPriorityClassName`). Both have `preemptionPolicy: Never` and values not above 0, so that a step pod never pushes a service off a node. Making them needs the right to create cluster-wide objects.

A warm pod for the lane is a different pod from one for builds, because the priority class is part of the pod.

## Shared nodes

The server tells a Station only about images of work that Station may take: the steps and past jobs are checked
with the same rules that decide which Sorties a Station is given (its pool, labels and `accept:` section), and
steps for Launch Stations are left out. A Station never learns another Flight's images that it may not run.

An image stays on the node after it is pulled, and Kubernetes lets a pod use an image that is already there
without checking its pull secret. So on hosted or multi-customer nodes, warming an image for one customer lets a
pod of another customer who knows the name use it. Either enable the `AlwaysPullImages` admission controller on
the cluster (a check with the Depot at every start, which costs part of what warming saves), or keep each customer on nodes
of their own, or leave `warm.images` and `warm.pods` off. Warm pods are never shared between steps, but the image
under them is the node's.

Images are named by their tag. A tag can move: a warm pod keeps the image it started with, and is replaced after
`warm.pod_idle`, so a step may run a tag that is up to that old. Pin images by digest to avoid it; a pod spec with a
digest never matches a pod made for another digest.

## Settings

| Setting | Default | What it does |
|---|---|---|
| `warm.images` | `false` | Keep the listed images ready |
| `warm.interval` | `30s` | How often to ask and tend |
| `warm.max_images`, `warm.max_bytes` | `20`, `20Gi` | Bounds on what is kept |
| `warm.pods` | `0` | Idle step pods (Kubernetes) |
| `warm.pod_idle`, `warm.pod_max_memory`, `warm.pod_max_cpu` | `30m`, `2Gi`, `2` | When a warm pod is replaced and how big a step may be |
| `kubernetes.urgent_priority_class_name` | none | Class of the pods of steps on the lane |
| `runner_pools[].release_first` | `false` | The Ramp gives steps on the lane a Station first |
| `queues.release_first_max_wait` | `2m` | A build that waited this long counts as urgent too |

They are written in the Station's file (see [the Station's settings](../reference/runner-config.md)), and in the chart as
`runner.warm.*` and `runner.kubernetes.urgentPriorityClassName` (see [chart values](../reference/helm-values.md)).

## What it measured

On a Podman Station, a step whose image is not on the machine took a median of 650 ms to reach its command
(95th percentile 848 ms) with a small image, and 118 ms (135 ms) when the Station had kept the image ready.
The time saved grows with the image: it is the whole pull. The test is
`TestMeasureWarmContainerStart` in `internal/executor`; set `LAUNCHWAY_WARM_MEASURE` to an image to run it.

On the load harness (50 Stations, 100 Sorties of three steps, three images), 50 Stations asking for the list every
second, thirty times as often as the default, made 1,800 calls with a median of 1 ms and a 95th percentile of 29 ms
and raised the server's CPU by about a sixth, with no change in the time to the first step (both are bound by
the number of Stations in a burst). The Kubernetes paths cannot be run on one machine; they are tested against a
fake API.
