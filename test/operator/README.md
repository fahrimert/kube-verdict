# ValidationRun API and local handoff test

The [sample request](../../config/samples/kubeverdict_v1alpha1_validationrun.yaml)
uses the namespaced `kubeverdict.fahrimert.github.io/v1alpha1` API. The CRD
registers a request type. With the [controller](../../internal/controller/validationrun.go)
and [local worker](../../cmd/runner/worker.go) running, creating a request
starts the fixed demo automatically. The controller runs in a Pod on the
disposable control cluster. The worker runs on the trusted Docker host.

| Field | Contract |
|---|---|
| `spec.experiment` | Required. Only `readonly-demo` is supported. |
| `spec.sandboxRef` | Required. Only `local-kind` is supported. |
| `spec.timeoutSeconds` | Experiment timeout in seconds, from 60 to 600. Defaults to 600. |
| `status.worker` | Last observation for the controller. Retained while cleanup is unverified. |
| `status.phase` | Progress or terminal state. `Completed` requires two conclusive verdicts and an evidence reference. |
| `status.candidateA`, `status.candidateB` | Per-patch decisions. An `Inconclusive` run records two `INCONCLUSIVE` verdicts. |
| `status.evidenceRef` | Run ID identifying the local report directory. |
| `status.observedGeneration`, `status.conditions` | Request generation and observed conditions such as `Finished`. |

Create a new request to change the specification. Normal create and update
operations cannot set the status. Both processes update the `/status`
subresource. Both status writers are trusted. Kubernetes
[RBAC](https://kubernetes.io/docs/reference/access-authn-authz/rbac/) grants
access to the subresource as a whole. Use only the isolated test setup.

## Installation and identities

Run `make verify-chart` with Helm on your PATH for the offline checks.
Run `make test-handoff` for the full installation test. Use the
[launcher](handoff.sh) only with the disposable local Kind setup. It checks
the node, network, API endpoint and context before bootstrapping the
[CRD](../../config/crd/bases/kubeverdict.fahrimert.github.io_validationruns.yaml)
and `kv-requests`. These two objects belong to the launcher.

Helm installs one release named `kube-verdict`. The [chart](../../charts/kube-verdict)
owns the [Deployment](../../charts/kube-verdict/templates/controller.yaml)
and [eight identity and access objects](../../charts/kube-verdict/templates/rbac.yaml).
Its [schema](../../charts/kube-verdict/values.schema.json) accepts only the
control cluster name and namespace UID. The former selects a preloaded image
tag. The latter is checked against the API by the controller and worker.
Input validation alone cannot establish the identity of a cluster.

The launcher passes an explicit kubeconfig and context to Helm with a clean
environment. It keeps worker credentials outside the chart. The build context
contains only the static controller binary. The Pod runs as UID 65532 with a
read-only root filesystem, no host mounts and no Docker socket. The namespace
enforces the [restricted Pod security standard](https://kubernetes.io/docs/concepts/security/pod-security-standards/).

| Account | ValidationRuns in `kv-requests` | Other project grants |
|---|---|---|
| `kv-controller` | Get, list, watch, update the resource for finalizers, update status | Get namespace `kv-requests` |
| `kv-worker` | Get, list, update status | Get namespace `kv-requests` |

The Pod uses its projected token. The harness requests a
[short-lived worker token](https://kubernetes.io/docs/reference/kubectl/generated/kubectl_create/kubectl_create_token/)
for 30 minutes. The worker connects to the verified loopback endpoint using
that token and the cluster CA. The harness removes the private test directory
on teardown. The launcher retains administrator access to its own control
cluster. The worker has local Docker access and runs under the same OS user.
These identities limit API calls and do not isolate the host from the worker.

After the cancellation test, the launcher stops the worker and checks for
outstanding requests before uninstalling. It verifies that all nine release
objects are gone and that the CRD and original namespace still exist.
Deleting the disposable cluster then removes those remaining objects.
This flow tests one local installation and removal. It does not cover
upgrades, concurrent releases or persistent clusters.

## Reproduce the API checks

Run `make tools` to install pinned binaries. The first Go build also needs
module downloads under `.tools/go-mod/`. Edit the [Go API](../../api/v1alpha1/validationrun_types.go)
and run `make generate` to refresh the deep copies and CRD. Use
`make verify-api` to detect drift without overwriting files.

With the local Kind node image and `jq` available, `make test-api` creates
one disposable control cluster. It tests defaulting, required fields,
allowlisted inputs, timeout bounds, strict field validation, immutable
requests and the separation of spec and status. Its status values are
synthetic. It does not deploy the demo.

## Run with real demo results

Run `make test-handoff` from the repository root after preparing the
[local images and tools](../sandbox/README.md). The test needs Helm, `jq` and
enough resources for two concurrent single-node Kind clusters. It creates
one control cluster and three successive experiment clusters on the local
Docker engine. Each experiment has its own teardown. It uses no existing
Kubernetes context. The outer test has a 20-minute timeout.

Before creating the control cluster, the [rollout test](controller_test.sh)
replays Pod listings locally. Run `bash test/operator/controller_test.sh`
with jq to repeat just this check. During a live restart, the harness waits
for the old UID to disappear and a single replacement to be Ready. It
rejects multiple possible replacements, an unexpected service account,
host mounts and API errors.

## What crosses the boundary

```text
Disposable control cluster       Trusted Linux host       Disposable experiment cluster
ValidationRun UID      ────────► local runner ──────────► fixed demo experiment
ValidationRun status   ◄──────── saved summary ◄───────── measurements and teardown
```

The harness creates the namespace and request, starts both programs and
observes the result. It never writes the experiment status. Both programs
require the verified UID of `kv-requests`. The worker also requires the
explicit Kind name and creates a separate cluster, bridge and kubeconfig
for each experiment. The controller uses only Kubernetes API operations.
It never launches a shell or calls Docker.

1. The controller watches ValidationRuns only in `kv-requests`. It checks
   the namespace identity, registers a finalizer and marks valid requests `Pending`.
2. A single local worker polls for accepted requests once per second when
   idle. It checks the request UID and generation before posting progress.
   The worker runs the local Kyverno CLI against the exact JSON submitted
   for each Deployment. The controller needs no Kyverno roles or binaries.
   The experiment deadline comes from the specification. The worker reports
   `Running`, `Baseline` and `Candidate` as it observes the sandbox steps.
   Brief intermediate states can be missed between polls.
3. The controller reconciles each observation without blocking on the
   experiment. It checks the two verdicts, run ID and verified cleanup at
   `Evaluating`, then publishes `Completed` or `Inconclusive`. A watchdog
   checks unfinished requests at the creation time plus the timeout and a
   five-minute cleanup allowance. Stale status writes conflict on the
   object's resource version.

The live test checks allowed and denied operations for both accounts. It
requests 480 seconds and replaces the controller Pod during `Running`.
It checks the new Pod UID, unchanged request and run IDs, final decisions,
conditions, recorded timeout and cleanup. It replays the UID against the
local journal and deletes the completed request.

## Worker restart

For the second request, the test sends SIGTERM to its own worker while a
sandbox exists. The worker cancels the experiment and lets the sandbox
verify teardown. The process saves the report and checksum before exiting
with the Kubernetes result still pending. The test checks the local evidence
and the pending status before starting another worker. The replacement reads
the existing UID and run ID, validates the checksum and publishes
`Inconclusive` with `CleanupVerified=True`. Replaying the UID at the command
line returns the same ID, two `INCONCLUSIVE` verdicts and exit code 1.
The test separately checks the Docker labels and workspace for leftovers.

## Cancellation

The [finalizer](https://kubernetes.io/docs/concepts/overview/working-with-objects/finalizers/)
`kubeverdict.fahrimert.github.io/cleanup` keeps the request visible during
deletion. An unclaimed request can be released immediately. Before creating a
sandbox the worker publishes its run ID and checks for deletion on each poll.
On cancellation it stops the experiment, waits for the sandbox teardown and
reports verified cleanup for that same UID and run ID. During Kind creation
the sandbox defers cancellation until it can verify node ownership.
In this Kind test, deletion advanced the resource generation by one. The
worker accepts that change only during deletion with the same spec, UID
and run ID. It drops any verdicts from this late acknowledgment.

The third request reuses the demo name with a new UID. The test scales the
controller to zero, deletes the active request and checks that the finalizer is still present
after the worker reports cleanup. It verifies both inconclusive verdicts in
the local report and checks that the run directory, containers and network
are gone. The controller then starts again and releases the request.

## Recovery on one host

[Dispatch](../../internal/dispatch/dispatch.go) uses a non-blocking Linux file
lock per UID in `reports/requests/<uid>/`. The first worker records the run ID
before creating resources. It stores the SHA-256 of the JSON evidence
after verifying teardown, even when a comparison was interrupted. A replay
checks the receipt against the published evidence. The recovery path for
a claimed request cannot start a new experiment or create a new journal.
`Completed` means both candidates received a decision. An individual candidate
may have failed.

| Condition | Worker response |
|---|---|
| Another invocation holds the lock | `Running` without starting a new experiment |
| Same UID with a complete, unchanged report and receipt | Original decisions and run ID |
| Interrupted comparison with valid cleanup evidence and receipt | `Inconclusive`, verified cleanup, no automatic rerun |
| Claim without a valid report and receipt | `Inconclusive`, cleanup unknown, no automatic rerun |
| Invalid UID or damaged request identity | Error before starting another experiment |

Replays require matching Kyverno and live Pod evidence to return a
conclusive verdict. Reports from older versions without the Kyverno check
can still document cleanup. Their decisions replay as `Inconclusive`.

Keep the journal and evidence together. Deleting the journal loses duplicate
protection. The receipt detects accidental edits within trusted local storage.
Anyone who can rewrite both files can also replace the receipt. Do not share
this directory across untrusted users or independent worker hosts.

If a worker is interrupted, inspect the run-specific Docker resources and
`.tools/<run-id>` before requesting a new experiment. Abrupt termination can
leave resources behind. This prototype can recover a published result after
a coordinator restart. It cannot resume a terminated worker midway through
a Pod check. If a local receipt exists, a restarted worker can also deliver
cleanup confirmation for a deleting or expired request. It cannot change
the verdicts in this case.

With missing or damaged evidence, deletion can remain pending. Use the
original request UID to locate `reports/requests/<uid>/run-id`. Compare that
ID with the worker observation, the report directory, and any matching
Docker resources. The following read-only checks use the local engine.
Use the exact run ID from the journal.

```sh
read -r -p 'Run ID: ' id
docker --host unix:///var/run/docker.sock ps -a --filter "label=io.x-k8s.kind.cluster=$id"
docker --host unix:///var/run/docker.sock ps -a --filter "label=kube-verdict.run=$id"
docker --host unix:///var/run/docker.sock network ls --filter "label=kube-verdict.run=$id"
```

Confirm node identity and network ownership before any manual recovery. Never
infer successful cleanup from elapsed time or remove resources by name alone.
Delete requests while the namespace and controller are still available.

## Local checks

`make test` runs the offline dispatch tests. These include a subprocess
that exits after writing its claim, a duplicate invocation during execution,
a replay after completion, a new UID, corrupted evidence and incomplete
request state. The ordinary `make validate` command still starts a new run
each time.
