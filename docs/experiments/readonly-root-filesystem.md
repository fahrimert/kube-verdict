# Does the demo still work with a read-only root filesystem?

The demo writes a temporary file before it starts listening for HTTP requests.
Once the server is running, `/smoke` writes, reads, compares and removes another
file. This lets us distinguish a startup failure from an HTTP failure.

## Reproduce locally

Follow the [Kind prerequisites](../../test/sandbox/README.md) and install
`jq` (tested with 1.7). Run from the repository root with the trusted local
demo image and the two prerequisite images already present.

```sh
make validate
```

Each run creates a temporary single-node cluster. The experiment starts only
after the sandbox checks succeed. It keeps the restricted namespace and its
default-deny policy, removes the probe Pod and creates one Deployment at a
time. Each Deployment and its Pod must be gone before the next case starts.
The test checks that the live Pods use the same runtime image ID and the
expected security settings and mounts.

| Manifest | Read-only root | Writable volume | Observed behavior |
|---|---|---|---|
| [Baseline](../../deploy/demo/baseline.yaml) | No | None | Ready. All three HTTP checks returned 200 and `ok`. |
| [Candidate A](../../deploy/demo/candidate-a.yaml) | Yes | None | Exit 1 during startup. HTTP checks could not run. |
| [Candidate B](../../deploy/demo/candidate-b.yaml) | Yes | 16 MiB memory-backed `emptyDir` at `/tmp` | Ready. All three HTTP checks returned 200 and `ok`. |

The sandbox prepares three JSON inputs using a client-side dry run. It allows
only the read-only flag change for A and the additional 16 MiB memory-backed
`emptyDir` mounted at `/tmp` for B. The trusted baseline and both candidates
must have the expected relationship before any of these Deployments can run.
For each scenario the local Kyverno CLI scans the in-memory JSON. The expected
result is `fail` for the baseline and `pass` for both candidates. The sandbox
hashes the same bytes independently, verifies the result and digest, then
pipes those bytes to kubectl. These checks cover the input to kubectl.
Kubernetes may default or mutate objects, so the live Pod checks still run.

The Go runner launches the existing sandbox script. After successful cleanup
it reads the live observations and evaluates each candidate against the same
baseline. It recognizes the demo's read-only startup failure only when the
termination, log and readiness evidence agree. A timeout, image pull failure,
or unhealthy baseline stops the comparison. Unknown failures or missing
measurements yield `INCONCLUSIVE`.

| Command | What a zero exit code means |
|---|---|
| `make validate` | Both candidates received a conclusive decision. A rejected candidate can produce `FAIL` in a successful run. |
| `make test-patches` | The live run also reproduced the documented decisions, A = `FAIL` and B = `PASS`. |
| `make test-feedback` | A triggered one local revision. B passed the repeated policy and runtime checks, and cleanup was verified. |
| `make test-full` | B passed policy, functionality, load, resources and Pod recovery across two matching runs with verified cleanup. |
| `make test-e2e` | The checked-in and generated candidates produced matching evidence, the unhealthy baseline and two disallowed changes were caught, and all five sandboxes were removed. |

Use `make test-verdict` to exercise only the decision rules offline.

The observation window is 60 seconds per Pod, with a five-second timeout per
poll. When a container keeps exiting, the runner waits for `CrashLoopBackOff`
and reads the previous container's logs. It checks that the Pod UID and
terminated container ID stayed the same during collection. Missing or
unrecognized startup evidence leaves the outcome inconclusive.
The demo checks each endpoint from inside the container with a two-second
HTTP timeout. The runner requests cancellation after ten minutes and allows
time for cleanup. The terminal shows the experiment steps and decisions.
The temporary kubeconfig, Pod snapshots, startup logs and image archive are
removed during teardown.

## Combined verdict for B

On 2026-12-29, [`make test-full`](../../README.md#get-one-verdict-for-b)
returned **PASS** for B. Run `kv-28d428777e5d` measured load and server
resources. After cleanup, run `kv-a260d7466a5a` measured Pod recovery.
The two runs used identical Deployment inputs for each scenario and the
same runtime image. Both cleanups were verified.

- Runtime image `sha256:d302a5ad4c9383ae0dd142cfca06c1de71ec16d05a5083392f0d3a2872cd430a`
- B manifest `sha256:3e2fd35628514a6cc2e1ad116013cb2ab994684788b17e5973fa7ea289cb91e5`

Both runs reproduced the policy violation on a healthy baseline. A passed
the policy and exited on read-only `/tmp`. B passed the policy, reached
Ready and served all three endpoints. Both versions under load returned
300 correct responses each, excluding warmup.

| Measurement | Baseline | B | B limit |
|---|---:|---:|---:|
| Median of round p95s (µs) | 974 | 1002 | 2974 |
| Server CPU (µs/request) | 434.53 | 367.41 | 543.17 |
| Highest sampled RSS (KiB) | 8124 | 8124 | 10172 |
| Replacement Pod serving HTTP (ms) | 1700 | 3050 | 6700 |

Recovery took longer for B but stayed within the preset limit.
The measurements describe one pair of local runs. Recovery time includes
polling and HTTP checks. RSS samples can miss peaks.

### Review example on 2026-12-31

The [local review](../../README.md#prepare-a-local-review-for-b) for
[commit 890a4c3](https://github.com/fahrimert/kube-verdict/commit/890a4c302ed337da5699b262ba16d0e5bb5cefda)
repeated the full test. The baseline and B each served 300 correct
responses. B passed all five checks. Both cleanups were verified.

| Measurement | Baseline | B | B limit |
|---|---:|---:|---:|
| Median of round p95s (µs) | 1158 | 1049 | 3158 |
| Server CPU (µs/request) | 415.84 | 334.62 | 519.80 |
| Highest sampled RSS (KiB) | 8124 | 8204 | 10172 |
| Replacement Pod serving HTTP (ms) | 3090 | 2130 | 8090 |

Run `kv-d9c9b6f29d4e` supplied load and server measurements.
Run `kv-875fbc71cbb4` supplied recovery measurements.
`make check-review` verified the local draft against that checkout.
This is a historical result. After any new commit, run `make review`
again before relying on a draft. The two dates show variation in
latency and recovery even for the same demo.

## How the local revision works

The [feedback experiment](../experiments.md#try-a-single-local-revision)
checks the baseline and generated A together before deploying either one.
It keeps the same cluster, network policy and baseline for both attempts.
The runner uses the ordinary evidence checks on the first two observations
to decide whether to request a revision. Only a confirmed read-only `/tmp`
failure qualifies. The local rule sees a fixed category. It receives no
logs, Pod details, credentials or free-form report text.

After A is removed, the sandbox can read one suggestion on a dedicated
pipe. The generator enforces its two-field input format. The sandbox
compares B with the original baseline and A, checks B with Kyverno, and
verifies the new Pod and HTTP responses. Failure to receive a suggestion
never falls back to the checked-in B. Missing cleanup evidence invalidates
the final comparison even if a revision was sent.

## Paired runs on 2026-12-26

`make test-comparison` ran the two strategies in separate Kind clusters.
The baseline was healthy in both. A passed Kyverno, then exited with code 1
before serving HTTP because it could not create a file in `/tmp`.

| Run ID | Strategy | Patch attempts | First verdict | Final verdict |
|---|---|---|---|---|
| `kv-099cd44e7c09` | Single attempt | 1 | FAIL | FAIL |
| `kv-df5aefc50835` | Local feedback | 2 | FAIL | PASS |

The single-attempt report contains just the baseline and A. Only the
second run generated B. It kept the root read-only, mounted a writable
`emptyDir` at `/tmp`, passed Kyverno and reached Ready. All three HTTP
checks returned `200 ok`. Both clusters were removed.

The [comparison](../../internal/evidence/comparison.go) requires matching
baseline and A evidence, including manifest digests, runtime image, policy
results and application observations. It rechecks the verdicts against
the measurements. Missing evidence or unverified cleanup prevents a paired
report. One pair cannot establish a success rate or predict how an AI
provider would behave.

## Local HTTP load

Follow [the load test instructions](../experiments.md#compare-response-times-under-load)
to repeat the experiment. The baseline and B use the same demo image in
one disposable Kind cluster per run. The [client](../../internal/load/load.go)
runs alongside the server inside the same container. They share a CPU
limit of 100m and a memory limit of 64Mi. There is no external load
generator or change to the namespace network policy.

Two pilot runs on 2026-12-26 sent requests back to back. The baseline
median p95 varied from 1,340 µs (`kv-55676762f5af`) to 25,732 µs
(`kv-a55d2d352081`). In the first pilot, one B round reached 22,629 µs
despite a median p95 of 1,578 µs. Equal request counts allowed different
request rates. The current protocol spaces starts by at least 20 ms and
never issues a burst to make up for delays. The acceptance rule stayed
the same. Pilot and paced results are separate.

The runner validates the warmup count, minimum gap and three complete
rounds before computing any latency. Each successful HTTP measurement
covers the request through reading the body. The wait between requests
is excluded. With invalid responses, the report shows counts and omits
latencies for that workload. A transport failure stops the probe.

### Paced runs on 2026-12-26

Each row covers 300 measured responses after warmup. All responses
matched. All times in the table are in microseconds.

| Kind run | Version | Round p95 values | Median p95 | B limit | Load result |
|---|---|---|---|---|---|
| `kv-b8b97b2efe0e` | Baseline | 1105, 1137, 1063 | 1105 | — | Reference |
| `kv-b8b97b2efe0e` | B | 997, 844, 927 | 927 | 3105 | PASS |
| `kv-6fe90cdacdcb` | Baseline | 1204, 929, 989 | 989 | — | Reference |
| `kv-6fe90cdacdcb` | B | 1035, 865, 1059 | 1035 | 2989 | PASS |

The smallest recorded gap was 20,006 µs. Both runs used runtime image
`sha256:08eec6ce2227c91775e2098eecc24d2d0507144296be0e9758caa907abcf8865`.
B was faster in one run and slower in the other. Both comparisons met
the local threshold. The order was fixed and the client shared resources
with the server, so these runs do not establish a general speed advantage.

## Server resource use

The [resource test](../experiments.md#compare-server-cpu-and-memory) adds
four snapshots to the existing workload. On requests 10, 110, 210 and 310,
the local client asks for counters on the successful `/smoke` response.
There are no extra HTTP requests. The [server](../../internal/load/resources.go)
checks the actual peer address and sends only two numbers.

- CPU time combines user and system time for the server process using
  [Linux getrusage with RUSAGE_SELF](https://man7.org/linux/man-pages/man2/getrusage.2.html).
  Consecutive differences give CPU time per 100-request round. The total
  divided by 300 gives mean CPU time per measured request. This includes
  readiness probes, sampling and other work by the server during the window.
- Resident set size (RSS) comes from the [Linux process memory summary](https://docs.kernel.org/filesystems/proc.html)
  in `/proc/self/smaps_rollup`. The highest of the last three samples is
  compared. The warmup sample is excluded. RSS is a process snapshot.
  It does not account for the entire container, including all memory
  charged to a memory-backed volume.

The client and server share the 100m CPU and 64Mi memory limits. The
client's counters are excluded. The [runner](../../internal/evidence/resources.go)
requires a passing load comparison before evaluating resources. It compares
integer CPU totals before rounding for display. Incomplete samples or a CPU
counter that does not advance produce `INCONCLUSIVE`. The cost field stays
`NOT_RUN`.

### Observations on 2026-12-29

Each comparison used the same runtime image for both versions. The first
two runs used a locally compiled Go 1.27.5 binary in the scratch runtime
while the builder registry was unavailable. A separate check used the
standard Dockerfile after registry access returned. Each row covers 300
measured responses per version, excluding warmup. All responses matched.

| Kind run | Baseline CPU (µs/request) | B CPU (µs/request) | Baseline max sample (KiB) | B max sample (KiB) | Resources |
|---|---:|---:|---:|---:|---|
| `kv-319df119f3d4` | 362.83 | 304.91 | 8116 | 8184 | PASS |
| `kv-590646dd06e3` | 405.85 | 304.91 | 8380 | 8296 | PASS |
| `kv-06666cc7a67c` (standard build) | 379.54 | 311.33 | 8188 | 8164 | PASS |

The two local-build runs used image digest
`sha256:96b8f50f943000b567b079f7a205bacb2b916e7296ed2e76da3ed5d15f197ab3`.
The standard build used
`sha256:d302a5ad4c9383ae0dd142cfca06c1de71ec16d05a5083392f0d3a2872cd430a`.
The baseline always ran first. The observed differences do not establish
that the patch reduces CPU consumption for other runs or workloads.

## Pod recovery

Run [the recovery test](../experiments.md#measure-pod-recovery) in a fresh
local Kind cluster. It uses the fixed deployments. The runner captures the
Deployment UID at creation and verifies the Pod → ReplicaSet → Deployment
chain before deleting a single healthy Pod. A conflict on the Pod UID or
resource version stops the experiment. The network policy stays in place.

The host samples Linux uptime with 10 ms resolution immediately before
the delete request. The sandbox polls for one Ready Pod with a different
UID after the old Pod disappears. It verifies the same ReplicaSet, image,
filesystem settings and zero restarts. It stops the clock after the local
client confirms HTTP 200 and the expected body on all three endpoints.
Ownership and readiness must still match afterwards. The replacement
probe runs once. An incomplete probe yields an inconclusive comparison.

### Observations on 2026-12-26

| Kind run | Baseline | B | B limit | Recovery |
|---|---|---|---|---|
| `kv-bed127745148` | 2,820 ms | 2,850 ms | 7,820 ms | PASS |
| `kv-b704dcff1477` | 2,720 ms | 2,160 ms | 7,720 ms | PASS |

Both runs used the same runtime image. In each, A failed at startup
before a recovery trial could apply. The JSON report records the times
under `recovery` and the outcome of this specific check under `resilience`.
The load test runs separately. Each pair used the baseline first and B
second. The timings include API, polling and probe overhead. These two
runs do not establish a speed advantage or predict service availability
during a node failure.

## Check security settings without a cluster

Run `make test-kyverno` with jq installed. The [12 cases](../../cmd/finding/security_integration_test.go)
use the real Kyverno CLI and the [same jq checks](../../test/sandbox/demo.jq)
as the runner. The test applies each change to a fresh in-memory copy and
checks B's Pod template as a simulated Pod. No variant is deployed.

| Change | Read-only root rule | Allowed manifests | B Pod settings |
|---|---|---|---|
| Original B | Pass | Yes | Match |
| Set the flag to false or remove it | Fail | No | Mismatch |
| Allow privilege escalation or override the user to root | Pass | No | Mismatch |
| Mount the service account token | Pass | No | Mismatch |
| Mount `/tmp` read-only or remove its volume size limit | Pass | No | Mismatch |
| Change the group ID, change the seccomp profile or add a capability in all three templates | Pass | No | Mismatch |
| Change only B's replica count | Pass | No | Match |

The offline test evaluates the checks independently to show what each one
catches. During a real experiment the runner stops before scanning or
deploying unapproved manifests. The fixed demo requires the expected Pod
and container security contexts, even when all templates change together.
The full Deployment comparison also catches edits outside the Pod spec.

## Repeat the experiment

Run `make test-e2e` with the same local images and tools. The [test script](../../test/e2e/run.sh)
starts five single-node Kind clusters in sequence. Each run gets a fresh
Docker bridge, kubeconfig and report directory on the same host.

1. Establish a healthy baseline and test the two checked-in candidate files.
2. Generate A and B from the trusted baseline and [local JSON proposals](../../deploy/proposals/).
   The test saves the generated files in a temporary directory and runs the
   same allowlist, Kyverno and runtime checks in a new cluster.
   The [comparison](../../test/e2e/compare.jq) checks
   the expected outcomes and requires the JSON records to match except for
   run IDs and timestamps. This includes all three Deployment digests,
   the runtime image digest, the startup failure and the verdict reasons.
3. Give temporary copies of all three Deployments an invalid listen address.
   The healthy isolation probes still run first. The baseline must then exit
   with code 1 before serving HTTP. The runner must skip both patches, report
   two `INCONCLUSIVE` decisions and return a nonzero exit status. The test
   checks this specific failure before accepting the run.
4. Move the writable mount in a temporary copy of B to `/unexpected`.
   This violates the allowed changes even though the read-only flag is
   still set. The harness must reject the comparison before deployment.
5. Change `runAsGroup` from 65532 to 65531 in all three temporary copies.
   The relative changes still look correct. The fixed identity check must
   stop the comparison before any demo Deployment runs.

For every run the script checks the Markdown table against the JSON, requires
verified cleanup and queries Docker for the run's node, probe target and
network. It also checks that the temporary sandbox directory is gone.
The test stops on failure. Previous reports stay in place.

## Read the evidence

Live commands print the path to `reports/<run-id>/report.md` and
`reports/<run-id>/evidence.json`. Open the Markdown file to compare the
configurations and decisions. The JSON contains the same results for tools.
For example, from the repository root, list each run and its decisions with

```sh
jq -r '[.run_id, .cleanup, (.scenarios[] | select(.verdict) | .verdict)] | @tsv' reports/*/evidence.json
```

The run ID doubles as the local Kind cluster name. Manifest digests cover
the Deployment JSON passed to kubectl. Compare `manifest_digest` with
`kyverno.manifest_digest` for each observed scenario. Image digests come
from Pod status.
The runner records recognized startup failures as categories and omits raw
logs, command output and kubeconfig data. Generated files stay local and
are ignored by Git.

A failed experiment can still have `VERIFIED` cleanup. The runner keeps
observations collected before the failure, marks missing data as `UNKNOWN`
and uses `NOT_RUN` for deliberately skipped checks. Missing cleanup
confirmation for the run means `UNVERIFIED` and both decisions become
`INCONCLUSIVE`. Inspect the named sandbox before taking any cleanup action.
The runner publishes both files together after the sandbox exits. A forced
stop of the runner or a storage error can prevent publication.

## End-to-end observations on 2026-12-23

The first two runs of `make test-e2e`, `kv-808ba94ad4c5` and
`kv-51d8dd4963fd`, produced the same evidence after excluding timestamps
and run IDs. In both runs the baseline served all three requests, A exited
with code 1 on a read-only `/tmp` and B served all three requests. A and B
both met the filesystem policy. Only B passed the runtime checks.

An early readiness warning appeared for B in the first cluster. B reached
Ready without restarting and returned the required HTTP responses in both
clusters. The comparison covers the recorded checks and decisions. Transient
Pod events and the number of restarts before a startup failure can vary.

In `kv-616ec816e6df` the baseline with the invalid listen address exited
with code 1. Its startup error category was `UNKNOWN`. The runner skipped
both candidates and reported `INCONCLUSIVE` for each. It returned exit
code 1 as required. The end-to-end test returned 0 after verifying the
reports and cleanup for all three runs.

These observations cover one Linux amd64 host, Kind v0.33.0, Kubernetes
v1.36.4 and the local images listed below. The test reused those images.
It did not measure performance, resilience or cost.

## Observations on 2026-12-22

Runs `kv-8b35ba93-c7c` and `kv-9841e53c-a01` reproduced the table on
Kind v0.33.0 with Kubernetes v1.36.4. All six Pods reported the same runtime
image digest, `sha256:2c25e2d5468fee176828c6645001767de520d3015898ec3804cda0477b2728c7`.
The local Docker image ID was
`sha256:6e939d7dbe7204038b1489077f0bb2a63f5d1c9ca78d620dd77795e2d65b06fb`.

In the second run candidate A logged the following error before opening its
HTTP port.

```text
Demo startup failed: temporary storage check failed: create temporary file: open /tmp/kube-verdict-4179121618: read-only file system
```

An early readiness warning also appeared on the baseline in the first run
and on candidate B in the second. In the second run, B initially refused
the readiness connection, then reached Ready with zero restarts and passed
the smoke check. The warning alone cannot identify a broken patch.

Both clusters and their test resources were removed. The result covers
startup and one file round trip per ready Pod under these conditions.
Sustained traffic, resilience and resource cost were not evaluated.
