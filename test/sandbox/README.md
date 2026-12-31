# Local Kind isolation check

Run from the repository root on Linux amd64 with a local Docker engine at
`/var/run/docker.sock` and a CLI supporting `docker image save --platform`.
Kind runs a privileged node container. Use only trusted local images and
synthetic data.

```sh
make tools
make image
docker pull alpine:3.21
docker pull kindest/node:v1.36.4@sha256:099e049362a1526b2db71494e1947aae99bd16290d7c895f2b7ea312e3cbfaed
make test-sandbox
```

With the three images already available, run just `make test-sandbox`. It
creates a single-node cluster on a fresh Docker bridge using Kind's experimental
`KIND_EXPERIMENTAL_DOCKER_NETWORK` setting. It keeps the generated kubeconfig
and image archive under `.tools/<run-name>/`. No existing cluster is needed.

The test first checks connectivity between two probe Pods and to a local
HTTP server outside the cluster. After applying `deny.yaml` to the test
namespace, the test requires both inbound and outbound probes to fail while
the control Pod still reaches the external server. The demo must also pass
its in-container HTTP checks. A failed kubectl command fails the test.

These checks cover the tested TCP paths on port 8080. They do not establish
complete isolation from the host, node, or other protocols. The two synthetic
probes run before policy enforcement to establish connectivity. Apply the
policy before deploying any future test workload.

The script removes the test endpoint, cluster, bridge and temporary directory
on exit. If node ownership cannot be verified, it stops and reports the run
name for inspection. Never publish the temporary kubeconfig.

For the [read-only filesystem experiment](../../docs/experiments/readonly-root-filesystem.md),
run `make validate` with `jq` installed. This runs the isolation checks first,
then checks the allowed manifest changes and runs the local Kyverno CLI on
each Deployment input before submitting it. Make installs the pinned CLI
on the first runner build. The runner prints verdicts after teardown.
Use `make test-patches` to also assert the documented outcomes.
Use `make test-feedback` for the [local revision experiment](../../docs/experiments.md#try-a-single-local-revision).
It generates A at startup and can generate B once, after the runner
verifies A's failure. The sandbox waits up to 15 seconds for the reply
after removing A. It never reads the checked-in B in this mode.
Use `make test-comparison` to run a single attempt followed by the local
revision experiment in a fresh cluster. The first sandbox stops after A.
The [paired report](../../docs/experiments.md#compare-one-attempt-with-one-revision)
links to the two individual runs.
Use `make test-load` with an up-to-date demo image for the
[fixed local HTTP workload](../../docs/experiments.md#compare-response-times-under-load).
It uses the existing deny policy. The client runs in the demo container,
targets only loopback and does not follow redirects. The sandbox checks
the 100m CPU and 64Mi memory limits before starting it and verifies Pod
identity, image, restart count and readiness afterwards.
Use `make test-resources` with the rebuilt image to run the same workload
and [sample the server process](../../docs/experiments.md#compare-server-cpu-and-memory).
Only explicit loopback requests to `/smoke` ask for counters. The test
uses the existing network policy and requires no additional permissions.
Use `make test-recovery` for the [Pod recovery check](../../docs/experiments.md#measure-pod-recovery).
It only targets the healthy baseline and B in `kube-verdict-test`. The
[ownership checks](recovery.jq) require one Deployment, one ReplicaSet
and one Pod before the deletion and after the replacement probe. Each
controller reference must point to the expected owner by name and UID.
The runner never retries a rejected deletion. A replacement that changes
image, restarts or fails the probe cannot produce a successful measurement.
Use `make test-full` for a [combined decision](../../README.md#get-one-verdict-for-b).
It runs the resource and recovery experiments in that order. Each has its
own ten-minute timeout and cleanup. A failed or incomplete first run stops
the sequence before any recovery test.
Use `make review` for the same two runs with the three manifest inputs
pinned to Git blobs from a clean local commit. A successful run adds
a [local review](../../README.md#prepare-a-local-review-for-b) to the
combined report. Other modes continue reading the working tree.
Use `make test-e2e` to compare the checked-in and locally generated
candidates in separate clusters. Three more runs cover an intentionally
unhealthy baseline, a disallowed mount and a change to the group ID in
all three manifests.
The patch experiments save the local
results under `reports/<run-id>/`. See
[Read the evidence](../../docs/experiments/readonly-root-filesystem.md#read-the-evidence)
for the cleanup status and how to inspect incomplete runs.
