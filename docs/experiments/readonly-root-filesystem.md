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

Both commands create their own sandbox. Use `make test-verdict` to exercise
only the decision rules offline.

The observation window is 60 seconds per Pod, with a five-second timeout per
poll. The demo checks each endpoint from inside the container with a two-second
HTTP timeout. The runner requests cancellation after ten minutes and allows
time for cleanup. The terminal shows the experiment steps and decisions.
The temporary kubeconfig, Pod snapshots, startup logs and image archive are
removed during teardown.

## Read the evidence

Both live commands print the path to `reports/<run-id>/report.md` and
`reports/<run-id>/evidence.json`. Open the Markdown file to compare the
configurations and decisions. The JSON contains the same results for tools.
For example, from the repository root, list each run and its decisions with

```sh
jq -r '[.run_id, .cleanup, (.scenarios[] | select(.verdict) | .verdict)] | @tsv' reports/*/evidence.json
```

The run ID doubles as the local Kind cluster name. Manifest digests cover
the Deployment JSON passed to kubectl. Image digests come from Pod status.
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
