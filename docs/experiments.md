# Running the experiments

Follow [local setup](../README.md#local-setup) first. The policy and
proposal checks need no cluster. The other experiments create and remove
temporary Kind clusters on the local Docker engine. Keep the reports on
the same trusted host. Each command below is an independent entry point.

- [Scan the demo policy](#check-the-same-manifests-with-kyverno)
- [Generate a candidate](#generate-a-candidate-locally)
- [Revise the patch once](#try-a-single-local-revision)
- [Get a combined decision](#get-one-verdict-for-b)
- [Prepare a review](#prepare-a-local-review-for-b)
- [Measure load](#compare-response-times-under-load), [server resources](#compare-server-cpu-and-memory) or [Pod recovery](#measure-pod-recovery)

## Check the same manifests with Kyverno

After `make tools`, use the local [Kyverno CLI](https://kyverno.io/docs/subprojects/kyverno-cli/)
to check the [read-only root policy](../config/kyverno/require-readonly-root.yaml).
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
[security cases](../cmd/finding/security_integration_test.go) with jq and Kyverno.
For example, adding the same Linux capability to every template preserves
the relative differences between them. B still meets the read-only root
rule. The [demo checks](../test/sandbox/demo.jq) reject the extra permission.
The test scans these variants in memory, with no cluster or application run.

For the combined test, use `make test-patches` with the
[local images](../README.md#local-setup), or `make test-handoff` to
exercise the same checks through the operator.
Both paths run Kyverno on the host before creating each Deployment.

The [reader](../internal/kyverno/report.go) accepts a single CLI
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

After `make tools`, try a [local proposal](../deploy/proposals/candidate-b.json).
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

The [generator](../internal/proposal/proposal.go) rejects missing, extra or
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

With the [demo prerequisites](../README.md#local-setup) and images available,
run `make test-feedback`. This terminal experiment uses a local rule and
requires no AI provider or credentials.

1. The runner generates A from the [first suggestion](../deploy/proposals/candidate-a.json).
   It checks the baseline and A in one disposable Kind cluster.
2. A must pass the filesystem policy and exit with code 1 while trying to
   write to a read-only `/tmp`. The runner also checks the baseline's health,
   Pod identities, manifest digests, runtime image and HTTP observations.
3. Only the category `READ_ONLY_TMP` reaches the [revision rule](../internal/proposal/revise.go).
   It requests a writable `/tmp` and keeps the root filesystem read-only.
   The runner closes the reply channel after this one suggestion.
4. KubeVerdict generates B from the baseline, checks the allowed changes
   and Kyverno policy again, and starts a fresh Pod for B. The runtime
   checks determine the outcome. There is no third attempt.

If A passes, fails for a different reason or lacks reliable evidence, the
runner skips B. The demo test requires A `FAIL`, B `PASS` and verified
cleanup. Look for `feedback.trigger` and `feedback.revisions` in the
[JSON evidence](../README.md#read-the-evidence). The revision count measures suggestions
sent. A sent suggestion alone cannot earn a passing verdict.

### Check rejected revisions

Run `make test-feedback-guards` with the same local images. Each of the
[three fixtures](../cmd/runner/rejection_test.go) runs in a fresh Kind cluster.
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

These [observations](experiments/readonly-root-filesystem.md#paired-runs-on-2026-12-26)
cover one demo and a local rule. The operator still uses the fixed patches.

## Get one verdict for B

After [local setup](../README.md#local-setup) with the current demo image,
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
runs from disk. This [local experiment](experiments/readonly-root-filesystem.md#combined-verdict-for-b)
does not deploy the patch to your cluster or estimate cloud costs.

## Prepare a local review for B

With [local setup](../README.md#local-setup), Git and a clean checkout,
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

With the [local prerequisites](../README.md#local-setup) installed, rebuild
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
[local measurements](experiments/readonly-root-filesystem.md#local-http-load)
cover this single-client workload only. The operator does not run it.

## Compare server CPU and memory

After [local setup](../README.md#local-setup), rebuild the demo image and run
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
return a nonzero exit status. The [measurements](experiments/readonly-root-filesystem.md#server-resource-use)
cover this demo process only. They can miss brief memory peaks and do not
measure total Pod consumption or cloud cost. The operator does not run this test.

## Measure Pod recovery

With the [local prerequisites](../README.md#local-setup) and cached images,
run `make test-recovery`. This standalone experiment deletes one healthy
demo Pod from the baseline and one from B in a fresh Kind cluster. A exits
at startup, so it has no recovery measurement. The operator never requests
these deletions.

The [sandbox](../test/sandbox/recovery.sh) checks that the Pod belongs to the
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

The [timings](experiments/readonly-root-filesystem.md#pod-recovery)
include API calls, polling and in-container checks. They cannot establish
how long a client experienced an outage.
