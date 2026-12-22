# Does the demo still work with a read-only root filesystem?

The demo writes a temporary file before it starts listening for HTTP requests.
Once the server is running, `/smoke` writes, reads, compares and removes another
file. This lets us distinguish a startup failure from an HTTP failure.

## Reproduce locally

Follow the [Kind prerequisites](../../test/sandbox/README.md) and install
`jq` (tested with 1.7). Run from the repository root with the trusted local
demo image and the two prerequisite images already present.

```sh
make test-patches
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

The test expects candidate A to fail **for a specific reason**. It checks
the exit code and the startup log for a read-only filesystem error at the
temporary file path. A timeout, image pull failure, or unhealthy baseline
stops the comparison. A successful test command means the observations
matched the table, including the failure of A.

The observation window is 60 seconds per Pod, with a five-second timeout per
poll. The demo checks each endpoint from inside the container with a two-second
HTTP timeout. Raw output goes to the terminal. The temporary kubeconfig,
Pod snapshots and image archive are removed during teardown.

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
