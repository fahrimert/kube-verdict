#!/usr/bin/env bash
# Sourced only after run.sh verifies a new control cluster.
sample=config/samples/kubeverdict_v1alpha1_validationrun.yaml
resource=validationruns.kubeverdict.fahrimert.github.io

setup_api() {
    k create -f config/crd/bases/kubeverdict.fahrimert.github.io_validationruns.yaml
    k wait --for=condition=Established "crd/$resource" --timeout=45s
    k create namespace kv-requests
}

# A transport or discovery error must never count as a schema rejection.
reject() {
    local expected=$1 message
    shift
    if message=$(k -n kv-requests "$@" 2>&1); then
        echo "Unexpectedly accepted $expected" >&2
        return 1
    fi
    if [[ $message != *"$expected"* ]]; then
        printf '%s\n' "$message" >&2
        return 1
    fi
    echo "Rejected as expected: $expected"
}

test_api() {
    local base fake saved
    base=$(k -n kv-requests create -f "$sample" --dry-run=client -o json)
    # Submit an apparently successful result on the ordinary create endpoint.
    fake='{"phase":"Completed","observedGeneration":1,"candidateA":"PASS","candidateB":"PASS","evidenceRef":"kv-000000000000"}'
    saved=$(jq --argjson fake "$fake" 'del(.spec.timeoutSeconds) | .status=$fake' <<< "$base" |
        k -n kv-requests create -f - -o json)
    jq -e '.metadata.generation==1 and .spec.timeoutSeconds==600 and .status==null' <<< "$saved" >/dev/null
    echo "Applied the timeout default and discarded client-supplied status"

    # Check a distinct request, with no existing object to cause an admission error.
    base=$(jq '.metadata.name="other"' <<< "$base")
    jq 'del(.spec.experiment)' <<< "$base" | reject "spec.experiment" create --dry-run=server -f -
    jq '.spec.experiment="shell"' <<< "$base" | reject "spec.experiment" create --dry-run=server -f -
    jq '.spec.sandboxRef="production"' <<< "$base" | reject "spec.sandboxRef" create --dry-run=server -f -
    jq '.spec.timeoutSeconds=59' <<< "$base" | reject "spec.timeoutSeconds" create --dry-run=server -f -
    jq '.spec.timeoutSeconds=601' <<< "$base" | reject "spec.timeoutSeconds" create --dry-run=server -f -
    jq '.spec.command="unused"' <<< "$base" | reject "spec.command" create --validate=strict --dry-run=server -f -
    jq '.spec.timeoutSeconds=60' <<< "$base" | k -n kv-requests create --dry-run=server -f -

    reject "spec is immutable" patch "$resource" demo --type=merge -p '{"spec":{"timeoutSeconds":300}}'
    reject "completion requires evidence" patch "$resource" demo --subresource=status --type=merge \
        -p '{"status":{"phase":"Completed","observedGeneration":1,"candidateA":"FAIL","candidateB":"PASS"}}'
    reject "verdicts require a terminal phase" patch "$resource" demo --subresource=status --type=merge \
        -p '{"status":{"phase":"Running","observedGeneration":1,"candidateB":"PASS"}}'
    reject "status.evidenceRef" patch "$resource" demo --subresource=status --type=merge \
        -p '{"status":{"phase":"Running","observedGeneration":1,"evidenceRef":"../other"}}'
    reject "an inconclusive run" patch "$resource" demo --subresource=status --type=merge \
        -p '{"status":{"phase":"Inconclusive","observedGeneration":1,"candidateA":"INCONCLUSIVE","candidateB":"PASS"}}'

    k -n kv-requests patch "$resource" demo --type=merge --subresource=status \
        -p '{"spec":{"timeoutSeconds":60},"status":{"phase":"Inconclusive","observedGeneration":1,"candidateA":"INCONCLUSIVE","candidateB":"INCONCLUSIVE"}}'
    k -n kv-requests patch "$resource" demo --type=merge -p "{\"status\":$fake}" -o json |
        jq -e '.metadata.generation==1 and .spec.timeoutSeconds==600 and
            .status.phase=="Inconclusive" and .status.candidateB=="INCONCLUSIVE"' >/dev/null
    k -n kv-requests get "$resource" demo
    echo "ValidationRun API checks passed"
}
