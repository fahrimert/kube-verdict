include "demo";

# The isolation probe is gone. Exactly one Deployment, ReplicaSet and Pod
# should remain in this run's namespace before and after the experiment.
def one($kind):
    [.items[] | select(.kind == $kind)] |
    if length == 1 then .[0] else error("ambiguous " + $kind) end;

def controlled_by($parent):
    (.metadata.ownerReferences | length == 1) and
    (.metadata.ownerReferences[0] |
        .controller == true and .apiVersion == "apps/v1" and
        .kind == $parent.kind and .name == $parent.metadata.name and
        .uid == $parent.metadata.uid);

def healthy_demo($scenario; $image):
    .metadata.deletionTimestamp == null and
    .metadata.namespace == "kube-verdict-test" and
    .metadata.labels.app == "demo" and
    (.spec | demo_pod($scenario)) and
    .spec.containers[0].resources.limits == {cpu:"100m",memory:"64Mi"} and
    (.status.containerStatuses | length == 1) and
    (.status.containerStatuses[0] | .imageID == $image and .restartCount == 0 and .ready == true) and
    any(.status.conditions[]; .type == "Ready" and .status == "True");

def owned_demo($deployment; $uid; $scenario; $image):
    one("Deployment") as $d | one("ReplicaSet") as $rs | one("Pod") as $p |
    select(all([$d,$rs,$p][];
        .metadata.namespace == "kube-verdict-test" and .metadata.deletionTimestamp == null and
        (.metadata.uid | type == "string" and length > 0))) |
    select($d.metadata.name == "demo" and $d.metadata.uid == $deployment and
        $d.spec.replicas == 1 and $rs.spec.replicas == 1 and
        ($rs | controlled_by($d)) and ($p | controlled_by($rs)) and
        $p.metadata.uid == $uid and ($p | healthy_demo($scenario; $image))) |
    {pod:$p.metadata.name, version:$p.metadata.resourceVersion, rs:$rs.metadata.uid};
