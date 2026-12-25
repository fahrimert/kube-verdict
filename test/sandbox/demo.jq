# Match the same security settings on a Deployment's Pod template and the
# admitted Pod. Keep the demo identities fixed even if all three inputs drift.
def demo_pod($scenario):
    .containers[0] as $c |
    (.containers | length == 1) and
    ((.initContainers // []) == []) and ((.ephemeralContainers // []) == []) and
    (.automountServiceAccountToken == false) and
    (.securityContext == {
        runAsNonRoot: true, runAsUser: 65532, runAsGroup: 65532, fsGroup: 65532,
        seccompProfile: {type: "RuntimeDefault"}
    }) and
    ($c.name == "demo") and ($c.image == "kube-verdict-demo:local") and ($c.imagePullPolicy == "Never") and
    ($c.securityContext == {
        allowPrivilegeEscalation: false, capabilities: {drop: ["ALL"]},
        readOnlyRootFilesystem: ($scenario != "baseline")
    }) and
    (if $scenario == "candidate-b" then
        .volumes == [{name:"tmp", emptyDir:{medium:"Memory", sizeLimit:"16Mi"}}] and
        $c.volumeMounts == [{name:"tmp", mountPath:"/tmp"}]
    else
        (.volumes // []) == [] and ($c.volumeMounts // []) == []
    end);

# Check every other field by comparing each candidate to the trusted base
# after removing only the settings already checked by demo_pod.
def allowed_initial:
    .[0] as $base | .[1] as $a |
    (length == 2) and
    ($base.spec.template.spec | demo_pod("baseline")) and
    ($a.spec.template.spec | demo_pod("candidate-a")) and
    ($a == ($base | .spec.template.spec.containers[0].securityContext.readOnlyRootFilesystem = true));

def allowed_manifests:
    .[1] as $a | .[2] as $b |
    (length == 3) and (.[0:2] | allowed_initial) and
    ($b.spec.template.spec | demo_pod("candidate-b")) and
    ($a == ($b | del(.spec.template.spec.volumes, .spec.template.spec.containers[0].volumeMounts)));
