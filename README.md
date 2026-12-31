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

Both A and B pass the same [Kyverno policy](config/kyverno/require-readonly-root.yaml).
Only B gives the application a writable directory for its temporary files.
KubeVerdict runs each case in a temporary Kind cluster and keeps the
observations and decisions on the host.

This local demo covers **one synthetic Go web server, one filesystem
policy and two patches**. The operator checks policy and application
behavior. The terminal runner can also measure load, CPU, memory and
recovery. The project makes no production changes and opens no pull requests.

[Local setup](#local-setup) · [Architecture](docs/architecture.md) ·
[Experiments](docs/experiments.md) · [Measurements](docs/experiments/readonly-root-filesystem.md) ·
[Operator guide](test/operator/README.md) · [License](LICENSE)

## Local setup

Use a trusted Linux amd64 machine with Bash, GNU Make, coreutils, curl, tar,
gzip, Git, jq and a local Docker engine at `/var/run/docker.sock`. Docker needs
BuildKit and `docker image save --platform` support. Allow space for two
concurrent single-node Kind clusters. Kind creates privileged node containers.
For the operator demo, provide Helm on your PATH (tested with v3.19.4).
`make tools` does not install Helm. The standalone patch tests work without it.

Clone the repository and run from its root. First-time setup needs network
access for tool binaries, Go modules and container images. To exercise the
decision rules without Docker, run only `make tools` and `make test-verdict`
after cloning.

```sh
git clone https://github.com/fahrimert/kube-verdict.git
cd kube-verdict
make tools
make doctor
make test
make image
docker --host unix:///var/run/docker.sock pull alpine:3.21
docker --host unix:///var/run/docker.sock pull kindest/node:v1.36.4@sha256:099e049362a1526b2db71494e1947aae99bd16290d7c895f2b7ea312e3cbfaed
make test-patches
```

A successful `make test-patches` prints a report path, `candidate-a: FAIL`
and `candidate-b: PASS`. A is the expected startup failure. If the baseline
is unhealthy or cleanup cannot be verified, treat the comparison as
`INCONCLUSIVE`.

## Choose a demo

| Goal | Command | What to inspect |
|---|---|---|
| [Check the policy](docs/experiments.md#check-the-same-manifests-with-kyverno) | `make test-kyverno` | Three manifests and 12 security cases, no cluster |
| [Test one rule-based revision](docs/experiments.md#try-a-single-local-revision) | `make test-feedback` | A fails on read-only `/tmp`, B gets one writable mount |
| [Exercise the operator](#run-the-operator-demo) | `make test-handoff` | Request status, restarts, cancellation and cleanup |
| [Measure B](#get-one-verdict-for-b) | `make test-full` | One decision across two matching experiments |
| [Draft a review](#prepare-a-local-review-for-b) | `make review` | Fresh measurements and a diff tied to a clean Git commit |

## How a request runs

```mermaid
flowchart LR
  subgraph control["Control cluster"]
    request["ValidationRun"] <--> controller["Controller"]
  end
  subgraph host["Trusted local host"]
    worker["Go worker"] --> reports["Local reports"]
    worker --> kyverno["Kyverno CLI"]
  end
  subgraph sandbox["Temporary experiment cluster"]
    demo["Baseline → A → B"]
  end
  request <-->|"request and status"| worker
  worker -->|"verified Kind context"| demo
```

The controller manages the request and its cleanup finalizer. The worker
runs on the host, where it can create and remove an experiment cluster.
The controller Pod has no Docker socket. See [architecture and failure
handling](docs/architecture.md) for the full sequence.

## Run the operator demo

Run `make test-handoff` after local setup. The test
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

## Get one verdict for B

`make test-full` compares the baseline and B under the same paced HTTP
workload. After a successful first run and cleanup, it starts a second
cluster and deletes one verified demo Pod from each healthy Deployment.
The replacement Pods must become Ready and pass three HTTP checks.
The two runs must agree on the runtime image and all three manifest digests.

| Result | Meaning |
|---|---|
| `PASS` | Policy, functionality, load, server resource and Pod recovery checks all passed. |
| `FAIL` | B had a confirmed application failure or exceeded a measured limit. |
| `INCONCLUSIVE` | Evidence was incomplete, inconsistent or unverifiable. |

Read **Final candidate-b** and `reports/full-<first-run-id>/report.md`.
Only a combined `PASS` returns zero. See the [measurement method](docs/experiments.md#compare-response-times-under-load)
and [recorded results](docs/experiments/readonly-root-filesystem.md#combined-verdict-for-b)
before interpreting the numbers.

## Prepare a local review for B

`make review` starts the same two experiments from a clean local commit.
Only a combined `PASS` adds the YAML diff, measurements and limits to the
report. Run the printed `make check-review RUN=...` command to verify the
draft without starting a cluster. A new commit or edited evidence makes
the draft stale. [Review scope](docs/experiments.md#prepare-a-local-review-for-b)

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

## License

[Apache License 2.0](LICENSE)
