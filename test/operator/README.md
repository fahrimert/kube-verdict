# ValidationRun API and local handoff test

The [sample request](../../config/samples/kubeverdict_v1alpha1_validationrun.yaml)
uses the namespaced `kubeverdict.fahrimert.github.io/v1alpha1` API. The CRD
registers a request type. With the [controller](../../internal/controller/validationrun.go)
and [local worker](../../cmd/runner/worker.go) running, creating a request
starts the fixed demo automatically. Both processes run on the test host.

| Field | Contract |
|---|---|
| `spec.experiment` | Required. Only `readonly-demo` is supported. |
| `spec.sandboxRef` | Required. Only `local-kind` is supported. |
| `spec.timeoutSeconds` | Experiment timeout in seconds, from 60 to 600. Defaults to 600. |
| `status.worker` | Last observation for the controller. Cleared on completion or an inconclusive result. |
| `status.phase` | Progress or terminal state. `Completed` requires two conclusive verdicts and an evidence reference. |
| `status.candidateA`, `status.candidateB` | Per-patch decisions. An `Inconclusive` run records two `INCONCLUSIVE` verdicts. |
| `status.evidenceRef` | Run ID identifying the local report directory. |
| `status.observedGeneration`, `status.conditions` | Request generation and observed conditions such as `Finished`. |

Create a new request to change the specification. Normal create and update
operations cannot set the status. Both processes update the `/status`
subresource. This prototype trusts status writers and uses the disposable
control cluster's local credentials. Separate RBAC identities and deployment
inside the cluster are pending. Use only the isolated test setup.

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
[local images and tools](../sandbox/README.md). The test needs `jq` and
enough resources for two concurrent single-node Kind clusters. It creates
both on the local Docker engine and removes them on exit. It uses no existing
Kubernetes context. The outer test has a 20-minute timeout.

## What crosses the boundary

```text
Disposable control cluster       Trusted Linux host       Disposable experiment cluster
ValidationRun UID      ────────► local runner ──────────► fixed M1 experiment
ValidationRun status   ◄──────── saved summary ◄───────── measurements and teardown
```

The harness creates the namespace and request, starts both programs and
observes the result. It never writes the experiment status. Both programs
require the explicit Kind name and verified UID of `kv-requests`. The worker
creates a separate cluster, bridge and kubeconfig for each experiment. The
controller uses only Kubernetes API operations. It never launches a shell
or calls Docker.

1. The controller watches ValidationRuns only in `kv-requests`. It checks
   the namespace identity and allowed inputs and marks the request `Pending`.
2. A single local worker polls for accepted requests once per second when
   idle. It checks the request UID and generation before posting progress.
   The experiment deadline comes from the specification. The worker reports
   `Running`, `Baseline` and `Candidate` as it observes the sandbox steps.
   Brief intermediate states can be missed between polls.
3. The controller reconciles each observation without blocking on the
   experiment. It checks the two verdicts, run ID and verified cleanup at
   `Evaluating`, then publishes `Completed` or `Inconclusive`. A watchdog
   checks unfinished requests at the creation time plus the timeout and a
   five-minute cleanup allowance. Stale status writes conflict on the
   object's resource version.

The live test requests 480 seconds, stops the controller during `Running`
and starts a new controller while the worker continues. It checks the same
request and run IDs, final decisions, conditions, recorded timeout and
cleanup. It also replays the UID against the local journal. The harness
removes both clusters after verification.

## Recovery on one host

[Dispatch](../../internal/dispatch/dispatch.go) uses a non-blocking Linux file
lock per UID in `reports/requests/<uid>/`. The first worker records the run ID
before creating resources. After a successful run it stores the SHA-256 of
the JSON evidence. A replay reads the published evidence and checks the
receipt. `Completed` means both candidates received a decision. An individual
candidate may have failed.

| Condition | Worker response |
|---|---|
| Another invocation holds the lock | `Running` without starting a new experiment |
| Same UID with a complete, unchanged report and receipt | Original decisions and run ID |
| Worker stopped after recording the ID, or evidence is incomplete or changed | `Inconclusive` and nonzero exit, no automatic rerun |
| Invalid UID or damaged request identity | Error before starting another experiment |

Keep the journal and evidence together. Deleting the journal loses duplicate
protection. The receipt detects accidental edits within trusted local storage.
Anyone who can rewrite both files can also replace the receipt. Do not share
this directory across untrusted users or independent worker hosts.

If a worker is interrupted, inspect the run-specific Docker resources and
`.tools/<run-id>` before requesting a new experiment. Abrupt termination can
leave resources behind. This prototype can recover a published result after
a coordinator restart. It cannot resume a terminated worker midway through
a Pod check. A deletion finalizer and multi-host scheduling are not implemented.
Deleting a request is not a reliable cancellation mechanism yet.

## Local checks

`make test` runs the offline dispatch tests. These include a subprocess
that exits after writing its claim, a duplicate invocation during execution,
a replay after completion, a new UID, corrupted evidence and incomplete
request state. The ordinary `make validate` command still starts a new run
each time.
