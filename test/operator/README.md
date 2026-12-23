# Local operator handoff experiment

Run `make test-handoff` from the repository root after preparing the
[local images and tools](../sandbox/README.md). The test needs `jq` and
enough resources for two concurrent single-node Kind clusters. It creates
both on the local Docker engine and removes them on exit. It uses no existing
Kubernetes context. The outer test has a 20-minute timeout.

## What crosses the boundary

```text
Disposable control cluster       Trusted Linux host       Disposable experiment cluster
ConfigMap request UID  ────────► local runner ──────────► fixed M1 experiment
Status annotation      ◄──────── saved summary ◄───────── measurements and teardown
```

The test script stands in for a future controller. It creates a fresh
namespace and an immutable ConfigMap for the fixed `readonly-demo` request.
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
a Pod check. It does not implement a CRD, controller, multi-host scheduling
or continuous reconciliation.

## Local checks

`make test` runs the offline dispatch tests. These include a subprocess
that exits after writing its claim, a duplicate invocation during execution,
a replay after completion, a new UID, corrupted evidence and incomplete
request state. The ordinary `make validate` command still starts a new run
each time.
