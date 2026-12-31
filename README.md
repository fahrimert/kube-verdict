# KubeVerdict

KubeVerdict tests a Kubernetes security patch against a running demo before
you decide whether to use it. The demo web server needs a writable `/tmp`
at startup. Both patches make its root filesystem read-only. Only one lets
the server start and serve requests.

| Deployment | Read-only root | Expected behavior | Verdict |
|---|---|---|---|
| [Baseline](deploy/demo/baseline.yaml) | No | Writes to `/tmp` and serves HTTP | Reference |
| [A](deploy/demo/candidate-a.yaml) | Yes | Exits when it tries to create a temporary file | `FAIL` |
| [B](deploy/demo/candidate-b.yaml) | Yes | Writes to a memory-backed `emptyDir` mounted at `/tmp` and serves HTTP | `PASS` |

This local prototype supports one synthetic workload and these fixed patches.
The operator and the table above cover policy, readiness and HTTP checks.
For a single decision that also covers load, server resources and Pod
recovery, use [the full local test](#get-one-verdict-for-b).

## Run the operator demo

Use a trusted Linux amd64 machine with Bash, GNU Make, coreutils, curl, tar,
gzip, jq and a local Docker engine at `/var/run/docker.sock`. Docker needs
BuildKit and `docker image save --platform` support. Allow space for two
concurrent single-node Kind clusters. Kind creates privileged node containers.
For the operator demo, provide Helm on your PATH (tested with v3.19.4).
`make tools` does not install Helm. The standalone patch tests work without it.

Run from the repository root. First-time setup needs network access for
tool binaries, Go modules and container images.

```sh
make verify-chart
make tools
make doctor
make test
make image
docker --host unix:///var/run/docker.sock pull alpine:3.21
docker --host unix:///var/run/docker.sock pull kindest/node:v1.36.4@sha256:099e049362a1526b2db71494e1947aae99bd16290d7c895f2b7ea312e3cbfaed
make test-handoff
```

With those dependencies cached, repeat just `make test-handoff`. The test
creates a temporary control cluster and registers the ValidationRun CRD.
It installs the [Helm chart](charts/kube-verdict) in `kv-requests`, checks
the permissions of both accounts, starts a worker on the host and submits
three requests in sequence. The [launcher](test/operator/README.md#installation-and-identities)
uses explicit temporary kubeconfigs. Once the requests are gone, it
uninstalls the release and checks that the CRD and namespace remain before
removing the control cluster.

| What the test does | What to look for |
|---|---|
| Replaces the controller Pod during an active run | Same experiment ID, `Completed`, A `FAIL` and B `PASS` |
| Stops the worker with SIGTERM and starts a new worker | Same ID, both verdicts `INCONCLUSIVE`, cleanup verified |
| Deletes an active request while the controller is offline | Worker tears down the sandbox. The controller releases the request when it returns. |

The test prints `kubectl get` and `kubectl describe` output for the first
request. `Completed` means the comparison produced two decisions. The two
verdicts tell you which patch passed. Cancellation messages during the
remaining checks are expected. Check the final exit code of Make.

## Check the same manifests with Kyverno

After `make tools`, use the local [Kyverno CLI](https://kyverno.io/docs/subprojects/kyverno-cli/)
to check the [read-only root policy](config/kyverno/require-readonly-root.yaml).
The first scan or runner build downloads [v1.20.0](https://github.com/kyverno/kyverno/releases/tag/v1.20.0)
under `.tools/` and checks both the archive and binary against pinned SHA-256
digests. These checks need neither a Kubernetes cluster nor Docker.

```sh
make finding | jq .
make test-kyverno
```

`make finding` prints the baseline assessment as JSON. A successful scan
can report `"policy_result":"fail"`. This means the demo Deployment violates
the policy. A command error or ambiguous report stops the scan without
producing an assessment.

| Manifest | Kyverno checks the root filesystem | Kind experiment |
|---|---|---|
| Baseline | `fail` | Server starts |
| A | `pass` | Server exits while writing to `/tmp` |
| B | `pass` | Server starts and passes HTTP checks |

`make test-kyverno` checks all three local manifests and 12
[security cases](cmd/finding/security_integration_test.go) with jq and Kyverno.
For example, adding the same Linux capability to every template preserves
the relative differences between them. B still meets the read-only root
rule. The [demo checks](test/sandbox/demo.jq) reject the extra permission.
The test scans these variants in memory, with no cluster or application run.

For the combined test, use `make test-patches` with the images
above, or `make test-handoff` to exercise the same checks through the operator.
Both paths run Kyverno on the host before creating each Deployment.

The [reader](internal/kyverno/report.go) accepts a single CLI
`openreports.io/v1alpha1` ClusterReport result for the fixed
[ValidatingPolicy](https://kyverno.io/docs/policy-types/validating-policy/)
and `apps/v1` Deployment `kube-verdict-test/demo`. It checks the source,
rule, resource identity, summary, exit code and actual setting. It omits
the raw message. The runner builds the Deployment JSON once, checks that
the candidates change only the permitted fields and sends the same bytes
to Kyverno and `kubectl create`. A missing or inconsistent check prevents
a positive verdict. The standalone scan can use different JSON formatting,
so compare digests within the same run. Kyverno runs locally and does not
watch in-cluster policy reports.

## Generate a candidate locally

After `make tools`, try a [local proposal](deploy/proposals/candidate-b.json).
The generator reads one JSON object from stdin and writes a candidate
Deployment to stdout. It uses the trusted demo baseline and needs no model,
Docker engine or cluster.

```sh
make propose < deploy/proposals/candidate-b.json | jq '.spec.template.spec.volumes'
make test-proposals
```

| Required boolean | Allowed values |
|---|---|
| `readOnlyRootFilesystem` | `true` |
| `writableTmp` | `false` reproduces A. `true` reproduces B with a 16 MiB memory-backed volume at `/tmp`. |

The [generator](internal/proposal/proposal.go) rejects missing, extra or
duplicate fields and inputs over 1,024 bytes. A proposal cannot choose a
command, image, arbitrary path or verdict. For example, this command exits
with an error and emits no Deployment.

```sh
echo '{"readOnlyRootFilesystem":true,"writableTmp":true,"verdict":"PASS"}' | make propose
```

Generation alone makes no runtime decision. `make test-e2e` compares the
checked-in manifests with generated candidates in separate Kind clusters.
The operator and `make validate` still use the checked-in demo files.

## Try a single local revision

With the [demo prerequisites](#run-the-operator-demo) and images available,
run `make test-feedback`. This terminal experiment uses a local rule and
requires no AI provider or credentials.

1. The runner generates A from the [first suggestion](deploy/proposals/candidate-a.json).
   It checks the baseline and A in one disposable Kind cluster.
2. A must pass the filesystem policy and exit with code 1 while trying to
   write to a read-only `/tmp`. The runner also checks the baseline's health,
   Pod identities, manifest digests, runtime image and HTTP observations.
3. Only the category `READ_ONLY_TMP` reaches the [revision rule](internal/proposal/revise.go).
   It requests a writable `/tmp` and keeps the root filesystem read-only.
   The runner closes the reply channel after this one suggestion.
4. KubeVerdict generates B from the baseline, checks the allowed changes
   and Kyverno policy again, and starts a fresh Pod for B. The runtime
   checks determine the outcome. There is no third attempt.

If A passes, fails for a different reason or lacks reliable evidence, the
runner skips B. The demo test requires A `FAIL`, B `PASS` and verified
cleanup. Look for `feedback.trigger` and `feedback.revisions` in the
[JSON evidence](#read-the-evidence). The revision count measures suggestions
sent. A sent suggestion alone cannot earn a passing verdict.

### Check rejected revisions

Run `make test-feedback-guards` with the same local images. Each of the
[three fixtures](cmd/runner/rejection_test.go) runs in a fresh Kind cluster.
The test observes the real startup failure of A and substitutes only the
response from the local rule.

| Proposed change | Expected result |
|---|---|
| Make the root filesystem writable again | Reject the weaker setting |
| Add `privileged: true` | Reject the extra field |
| Include `verdict: PASS` | Reject the attempt to set the outcome |

The runner validates the entire response before sending anything to the
sandbox. For this failure, only a read-only root with writable `/tmp`
qualifies. The valid response is encoded as one line. Duplicate fields,
trailing documents and an unchanged A are rejected.

On rejection, `feedback.rejected` is true and `feedback.revisions` is zero.
A retains its observed `FAIL`. B is skipped and marked `INCONCLUSIVE`.
The runner stores no rejected response text. The test succeeds only when
the expected stop and cleanup are confirmed.

### Compare one attempt with one revision

Run `make test-comparison` with the same local images. The runner creates
two disposable Kind clusters in sequence. Both start with the same
baseline and generate A from the same suggestion.

| Run | What happens after A fails on read-only `/tmp` | Observed result |
|---|---|---|
| Single attempt | Stop and clean up. B is never generated. | A `FAIL` |
| Local feedback | Allow one revision and test B with writable `/tmp`. | A `FAIL` → B `PASS` |

Open `reports/comparison-<first-run-id>/report.md` for links to both
reports. The adjacent `comparison.json` records the shared digests, run
IDs, patch counts and verdicts. The baseline does not count as an attempt.
The runner requires matching initial measurements and verified cleanup
before publishing the pair. A measured failure of B stays in the comparison
and makes the command fail.

These [observations](docs/experiments/readonly-root-filesystem.md#paired-runs-on-2026-12-26)
cover one demo and a local rule. The operator still uses the fixed patches.

## Get one verdict for B

After [local setup](#run-the-operator-demo) with the current demo image,
run `make test-full`. The terminal runner starts two temporary Kind clusters
in sequence. Each run repeats the baseline and both fixed patches. A must
fail at startup because it cannot write to `/tmp`.

1. Check the filesystem policy, readiness and HTTP responses. Measure
   [latency](#compare-response-times-under-load) and
   [CPU and memory](#compare-server-cpu-and-memory) under the same load.
2. Only after those checks and cleanup succeed, test
   [recovery](#measure-pod-recovery) by deleting one verified demo Pod
   each for the baseline and B in the second cluster.

Read **Final candidate-b** or open `reports/full-<first-run-id>/report.md`.
The adjacent `verdict.json` lists each check and the source run IDs.
The earlier per-run verdicts cover only policy and functionality.

| Final result | Meaning |
|---|---|
| `PASS` | B passed all five checks with matching image and manifest digests, matching criteria and verified cleanup. |
| `FAIL` | B had a confirmed functional failure or exceeded a measured limit. |
| `INCONCLUSIVE` | Required evidence was missing, inconsistent or unverifiable. |

Only a final `PASS` returns zero. The runner checks the saved reports
against the current measurements before deciding. It never selects old
runs from disk. This [local experiment](docs/experiments/readonly-root-filesystem.md#combined-verdict-for-b)
does not deploy the patch to your cluster or estimate cloud costs.

## Prepare a local review for B

With [local setup](#run-the-operator-demo), Git and a clean checkout,
run `make review`. This starts a fresh [full test](#get-one-verdict-for-b).
Both sandboxes read the three demo YAML files directly from the same
local Git commit. The runner checks the checkout again before publication.

Only a combined `PASS` adds a review draft to
`reports/full-<first-run-id>/report.md`. It includes the baseline-to-B
diff, the reason A failed, measurements and limits, the runtime image
digest, links to both local reports and the scope of the experiment.
A failed or incomplete test cannot produce a draft.

Use the exact verification command printed by the runner, for example

```sh
make check-review RUN=kv-0123456789ab
```

This local check starts no cluster. It compares the saved draft and
verdict with the current commit, diff and both evidence bundles.
A changed report, a dirty checkout or a new commit invalidates the review.
Run `make review` again on the desired clean commit.

The commit identifies the manifest source. The image digest identifies
the tested binary independently. The runner does not prove how the image
was built, check a remote branch, open a PR or apply changes to Git.
The checksum detects accidental changes in trusted local storage. Anyone
who controls all the files can also replace the checksum.

## Compare response times under load

With the [local prerequisites](#run-the-operator-demo) installed, rebuild
the demo image to include the load client, then run the standalone test.

```sh
make image
make test-load
```

The runner tests the fixed deployments in one disposable Kind cluster.
After the ordinary HTTP checks, a single client inside each healthy demo
Pod sends requests to its own `/smoke` endpoint. Each request writes,
reads and removes a temporary file. A exits at startup and gets no load.

For the baseline and B, the client warms up with 10 successful requests,
then measures three rounds of 100 sequential requests. It spaces request
starts at least 20 ms apart, with at most one request in flight. Each
response must be HTTP 200 with exactly `ok\n`. The client allows 2 seconds
per request and 30 seconds for the entire workload in each Pod.

Read the **Local HTTP load** section in `reports/<run-id>/report.md` or
the `load` field in `evidence.json`. Each round's p95 is the 95th fastest
response out of 100. We compare the middle of the three p95 values.
B may exceed the baseline by up to 25% or 2 ms, whichever is larger.
This tolerance is specific to the demo. Check individual rounds for spikes.

An invalid measured response from B or excess latency fails the load check.
Missing samples, an unhealthy baseline, failed warmup, transport errors or
unverified cleanup make it inconclusive. In both cases the command exits
with an error. The ordinary policy and smoke verdicts remain separate.
The client shares the server's CPU and memory limits. The
[local measurements](docs/experiments/readonly-root-filesystem.md#local-http-load)
cover this single-client workload only. The operator does not run it.

## Compare server CPU and memory

After [local setup](#run-the-operator-demo), rebuild the demo image and run
the standalone resource experiment.

```sh
make image
make test-resources
```

The runner repeats the [paced HTTP workload](#compare-response-times-under-load)
on the baseline and B. The server samples its own CPU time and resident
memory (RSS) on the last warmup request and at the end of each round.
The client runs in another process and shares the container limits.
A never starts serving requests and has no resource measurements.

Read **Server resources** in `reports/<run-id>/report.md` or `resources`
in `evidence.json`. Both limits are relative to that run's baseline.

| Server measurement | Allowed increase for B |
|---|---|
| Mean CPU time per request over 300 responses | Larger of 25% or 100 µs per request |
| Highest RSS sample at the end of a round | Larger of 20% or 2 MiB |

Exceeding either limit fails the resource check. A failed load comparison,
missing counters or unverified cleanup makes it inconclusive. Both outcomes
return a nonzero exit status. The [measurements](docs/experiments/readonly-root-filesystem.md#server-resource-use)
cover this demo process only. They can miss brief memory peaks and do not
measure total Pod consumption or cloud cost. The operator does not run this test.

## Measure Pod recovery

With the [local prerequisites](#run-the-operator-demo) and cached images,
run `make test-recovery`. This standalone experiment deletes one healthy
demo Pod from the baseline and one from B in a fresh Kind cluster. A exits
at startup, so it has no recovery measurement. The operator never requests
these deletions.

The [sandbox](test/sandbox/recovery.sh) checks that the Pod belongs to the
Deployment it created. It issues a normal deletion with UID and resource
version preconditions. It waits for the old Pod to disappear and a new Pod
from the same ReplicaSet to become Ready. The replacement must run the same
image with the expected filesystem settings and pass all three HTTP checks.

The **Pod recovery** section of `report.md` and `recovery` in `evidence.json`
show the measured times and the local limit. B may take up to five seconds
longer than the baseline, with a maximum of 30 seconds. A verified late
recovery fails. An unhealthy reference, a baseline over 30 seconds, missing
evidence within 60 seconds or unverified cleanup makes the comparison
inconclusive. Both outcomes return a nonzero exit status. The ordinary
policy and smoke verdicts remain separate.

The [timings](docs/experiments/readonly-root-filesystem.md#pod-recovery)
include API calls, polling and in-container checks. They cannot establish
how long a client experienced an outage.

## How a request runs

```text
Control Kind cluster             Trusted Linux host        Experiment Kind cluster
ValidationRun + controller  <--> local Go worker     ---> baseline, patch A, patch B
        status                        |
                                      +--> reports/<run-id>/
```

1. The [controller](internal/controller/validationrun.go) watches
   [ValidationRun requests](config/samples/kubeverdict_v1alpha1_validationrun.yaml)
   in `kv-requests`. It adds a cleanup finalizer and accepts the fixed demo.
2. The [worker](cmd/runner/worker.go) records the request UID and run ID
   before creating a separate Kind cluster. Docker access stays on the host.
3. The [sandbox](test/sandbox/README.md) checks selected TCP paths, applies
   the network policy, verifies each manifest with Kyverno and runs each
   Deployment in turn. The runner checks
   the live Pod settings and startup, readiness, and HTTP 200 with body `ok`
   on `/healthz`, `/readyz` and `/smoke` where the app starts.
4. The worker tears down the experiment and saves evidence. The controller
   publishes the decisions, conditions and a reference to the local report.
   Missing measurements, an unhealthy baseline or unverified cleanup prevent
   a successful comparison.

## Read the evidence

Copy the run ID from the `EVIDENCE` column or the printed report path.
Reports stay on the host after the disposable clusters are gone.

```sh
read -r -p 'Run ID from the demo: ' id
cat "reports/$id/report.md"
jq '{run_id, cleanup, run_error, scenarios: [.scenarios[] | {name, manifest_allowed, kyverno: .kyverno.policy_result, policy, readiness, http_smoke, verdict, reason}]}' "reports/$id/evidence.json"
```

In the report, `manifest_allowed` records the comparison with the permitted
demo changes. `kyverno.policy_result` covers the static policy and `policy`
records the observed live Pod setting. The baseline must violate the policy
and run successfully. Both candidate checks must pass before a working
application can receive `PASS`.

A request UID gets one attempt per intact local journal. On restart the
worker checks the saved run ID and report checksum. It can recover a result
or a cleanup confirmation. An interrupted comparison stays inconclusive.
Keep `reports/requests/` with the evidence. Use a new request UID for a fresh
experiment after checking cleanup.

A forced process kill, host failure or missing receipt can leave resources
and a pending deletion. Inspect the journal, report and `.tools/<run-id>/`
before taking action. Never remove resources based only on their names.
The [operator guide](test/operator/README.md) covers permissions and recovery.
Keep kubeconfigs, tokens and reports private. Use only trusted local data.
The network checks cover specific paths and do not prove complete isolation.

## Other checks

| Command | Scope |
|---|---|
| `make test` | Go tests, including interrupted claims and changed evidence |
| `make verify-api` | Check generated API files for drift |
| `make verify-chart` | Lint the chart and test accepted and rejected inputs without a cluster |
| `make test-api` | Verify the CRD and its status rules in a disposable cluster |
| `make validate` | Compare both patches once without the operator |
| `make test-e2e` | Compare fixed and generated candidates, then test an unhealthy baseline, a disallowed mount and a shared group change |

See the [experiment notes](docs/experiments/readonly-root-filesystem.md)
for measurement details and the [project plan](PLANS.md) for milestones.
