# How KubeVerdict decides whether a patch works

A read-only root filesystem satisfies the demo policy. The
[web server](../cmd/demo-app) still needs to create a file under `/tmp`
before it can listen. KubeVerdict compares three deployments of the same
image. This separates a policy decision about an input from an observation
about the running application.

| Check | Baseline | A | B |
|---|---|---|---|
| Root filesystem | Writable | Read-only | Read-only |
| Added writable mount | None | None | 16 MiB memory-backed `emptyDir` at `/tmp` |
| Expected Kyverno result | Fail | Pass | Pass |
| Startup | Ready | Exit 1 on read-only `/tmp` | Ready |
| Three HTTP checks | Pass | Skipped | Pass |
| Expected decision | Healthy reference | `FAIL` | `PASS` |

## One ValidationRun

The [sample request](../config/samples/kubeverdict_v1alpha1_validationrun.yaml)
selects the fixed `readonly-demo` experiment and `local-kind` sandbox. The
[API](../api/v1alpha1/validationrun_types.go) accepts a timeout from 60 to
600 seconds. The request carries no user-supplied manifest, command or
cluster credentials.

```mermaid
sequenceDiagram
    participant T as Test launcher
    participant K as Control API
    participant C as Controller Pod
    participant W as Host worker
    participant S as Disposable Kind cluster
    T->>K: Create ValidationRun
    K-->>C: Notify reconciler
    C->>K: Set cleanup finalizer and Pending
    W->>K: Claim request and record run ID
    W->>S: Create and verify environment
    loop Baseline, A, B in order
        W->>W: Check permitted changes and run Kyverno
        W->>S: Submit the scanned Deployment JSON
        S-->>W: Pod identity, settings, startup and HTTP results
    end
    W->>S: Tear down and verify cleanup
    W->>W: Save local evidence and receipt
    W->>K: Publish worker observation
    K-->>C: Notify reconciler
    C->>K: Publish decisions and evidence reference
```

The [launcher](../test/operator/handoff.sh) installs the
[Helm chart](../charts/kube-verdict) in a temporary control cluster.
The [controller](../internal/controller/validationrun.go) reconciles short
status updates. The [worker](../cmd/runner/worker.go) handles one request
at a time on the Docker host. It creates the experiment cluster on a
separate Docker bridge. The controller never receives Docker access or
the experiment kubeconfig.

The controller and worker pin the UID of `kv-requests`. Both can update
request status, so the design trusts both writers. The controller also
updates the resource to manage its finalizer. The [permission tests](../test/operator/README.md#installation-and-identities)
exercise the two service accounts independently.

## What makes a measurement usable

1. The [sandbox launcher](../test/sandbox/run.sh) verifies the new Kind node,
   network, loopback API endpoint and explicit kubeconfig context. It tests
   selected inbound and outbound TCP paths before and after applying a
   default-deny policy. It checks the local probe after isolation.
2. The [manifest checks](../test/sandbox/demo.jq) constrain both the common
   Pod configuration and the differences between deployments. The host
   scans the prepared Deployment JSON with the Kyverno CLI and submits
   the same bytes to Kubernetes. The [runner](../test/sandbox/patches.sh)
   also checks the admitted Pod because the API can change an object.
3. The [observation reader](../cmd/runner/observations.go) checks distinct
   Pod identities, runtime image digests and the static and live policy
   evidence. It recognizes A's failure only when startup exit, readiness
   and the known temporary-file error agree. A healthy Pod must answer
   `/healthz`, `/readyz` and `/smoke` with HTTP 200 and exactly `ok\n`.
   The smoke endpoint writes, reads, checks and removes a temporary file.
4. The [decision rules](../internal/validation/verdict.go) require a
   working baseline that violates the target policy. Missing inputs,
   an unexplained startup failure or unverified cleanup prevent a pass.
   The [evidence writer](../internal/evidence/report.go) publishes JSON
   and Markdown together, excluding raw logs and credentials.

## What survives a restart

| Event | Result |
|---|---|
| Controller Pod restarts | The worker continues. The controller reads request status again. |
| Worker stops during a run | A graceful stop requests cleanup. A restarted worker can deliver a saved receipt. The interrupted experiment stays inconclusive. |
| An active request is deleted | The worker stops the experiment. The finalizer holds the request until cleanup is verified. |
| Evidence is missing after a claim | A replay cannot start a second experiment for that UID while the journal is intact. Cleanup may require inspection. |

The [journal](../internal/dispatch/dispatch.go) lives under
`reports/requests/<uid>/` on one trusted host. The run ID links the request
to `reports/<run-id>/`. A completed request can contain a failed patch.
Check the individual decisions and the cleanup condition. For interrupted
runs, follow the [recovery guide](../test/operator/README.md) before retrying.

## Which features run together

| Entry point | Input | Output |
|---|---|---|
| `make test-handoff` | ValidationRun and fixed local files | Two policy and functional decisions, status and evidence |
| `make test-feedback` | Local two-boolean proposal | One revision after a recognized failure, followed by a new test |
| `make test-full` | Fixed local files | Combined B decision after load, resources and recovery |
| `make review` | Three manifest blobs from one clean Git commit | Full decision and, on success, a review draft with a diff |
| `make check-review RUN=...` | Named local draft and both source reports | Consistency check against the local checkout, with no cluster |

The [revision rule](../internal/proposal/revise.go) consumes a recognized
failure category. It uses no AI service. The [combined decision](../internal/evidence/full.go)
requires A to reproduce the expected failure and B to pass five checks
across two matching experiments. The [review check](../internal/evidence/review.go)
detects changed files in trusted storage. It cannot attest to the image
build or detect a remote branch moving independently of local HEAD.

## Limits of the demo

Kind runs privileged nodes on the local Docker host. The tested network
paths do not establish full isolation. Use trusted synthetic inputs only.
The [measurements](experiments/readonly-root-filesystem.md) describe
a single client, sampled process memory and one replacement per healthy
deployment. They cannot predict production traffic, total Pod memory,
client-visible downtime or cloud bills. No step deploys a fix to another
cluster or sends a review to GitHub.
