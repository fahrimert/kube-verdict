# KubeVerdict local operator chart

This chart installs one controller Deployment, two ServiceAccounts and
their RBAC bindings and roles. The worker stays on the Docker host.
The chart grants both accounts access to the name and UID check for
`kv-requests` and limits ValidationRun permissions to that namespace.

## Check the chart offline

From the repository root with Helm on your PATH, run `make verify-chart`.
To inspect the rendered objects with synthetic values, use

```sh
helm template kube-verdict charts/kube-verdict --namespace kv-requests \
  --set-string controlName=kv-01234567-89a \
  --set-string namespaceUID=01234567-89ab-cdef-0123-456789abcdef
```

## Run the installation test

Follow the [operator demo](../../README.md#run-the-operator-demo) and use
`make test-handoff`. The launcher creates a disposable Kind cluster, checks
its identity, installs the CRD and creates the restricted namespace.
It then supplies both required values to Helm.

| Value | Source | Purpose |
|---|---|---|
| `controlName` | Verified local Kind name | Select the preloaded `kube-verdict-controller` image tag |
| `namespaceUID` | UID of the new `kv-requests` namespace | Bind the controller to this namespace instance |

The test waits for request cleanup and removes the release before deleting
the cluster. The release owns neither the namespace nor the ValidationRun
CRD. This chart targets one release in the temporary control cluster only.
