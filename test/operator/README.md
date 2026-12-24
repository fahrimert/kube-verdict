# ValidationRun API and local handoff test

The [sample request](../../config/samples/kubeverdict_v1alpha1_validationrun.yaml)
uses the namespaced `kubeverdict.fahrimert.github.io/v1alpha1` API. The CRD
registers a request type. A test script currently drives the worker. Creating
a resource alone does not start an experiment.

| Field | Contract |
|---|---|
| `spec.experiment` | Required. Only `readonly-demo` is supported. |
| `spec.sandboxRef` | Required. Only `local-kind` is supported. |
| `spec.timeoutSeconds` | Defaults to 600. The schema accepts 60–600 seconds. The handoff test uses only the 600-second demo profile. |
| `status.phase` | Progress or terminal state. `Completed` requires two conclusive verdicts and an evidence reference. |
| `status.candidateA`, `status.candidateB` | Per-patch decisions. An `Inconclusive` run records two `INCONCLUSIVE` verdicts. |
| `status.evidenceRef` | Run ID identifying the local report directory. |
| `status.observedGeneration`, `status.conditions` | Request generation and observed conditions such as `Finished`. |

Create a new request to change the specification. Normal create and update
operations cannot set the status. The test writes through the `/status`
subresource. Restricting who can write to that endpoint is a later RBAC step.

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

The test script stands in for a future controller. It creates a fresh
namespace and a ValidationRun for the fixed `readonly-demo` request.
Only the Kubernetes UID is passed to the runner. The control object cannot
specify a command, manifest path, Docker endpoint or kubeconfig. The host
uses a distinct, verified context and Docker bridge for each cluster.
Neither cluster needs the other's credentials. This test does not require
or exercise a direct Pod-to-cluster connection.

The script presents the same UID to separate runner processes. During the
first experiment it expects `Running`. After the first worker exits it asks
again, before posting the final status. The test checks that the response
matches the original run ID and the A and B verdicts. The status write tests
the Kubernetes UID to avoid updating a replacement request. It then reads
the status back from the control cluster.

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
a Pod check. It does not implement a controller, multi-host scheduling
or continuous reconciliation.

## Local checks

`make test` runs the offline dispatch tests. These include a subprocess
that exits after writing its claim, a duplicate invocation during execution,
a replay after completion, a new UID, corrupted evidence and incomplete
request state. The ordinary `make validate` command still starts a new run
each time.
