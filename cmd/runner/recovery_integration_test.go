//go:build integration

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"testing"

	"github.com/fahrimert/kube-verdict/internal/manifest"
)

// Exercise the actual sandbox functions with a fake kubectl. No cluster or
// network access is needed. Record every attempted deletion, even on failure.
func TestRecoveryOwnership(t *testing.T) {
	t.Chdir("../..")
	f, err := os.Open("deploy/demo/candidate-b.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, err := manifest.ReadDemo(f)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}

	const script = `set -euo pipefail
source test/sandbox/recovery.sh
name=kv-123456abcdef
context=kind-$name
KUBECONFIG=$PWD/.tools/$name/kubeconfig
ns=kube-verdict-test
check_ok=$'/healthz 200 ok\n/readyz 200 ok\n/smoke 200 ok'
fixtureBefore=$(jq -c '
  def ref($kind;$name;$id): [{controller:true,apiVersion:"apps/v1",kind:$kind,name:$name,uid:$id}];
  .metadata.uid="dep" | {items:[.,
    {kind:"ReplicaSet",spec:{replicas:1},metadata:{namespace:.metadata.namespace,uid:"rs",name:"demo-abc",ownerReferences:ref("Deployment";"demo";"dep")}},
    {kind:"Pod",spec:.spec.template.spec,metadata:{namespace:.metadata.namespace,uid:"old",name:"demo-abc-xyz",resourceVersion:"42",labels:{app:"demo"},ownerReferences:ref("ReplicaSet";"demo-abc";"rs")},
    status:{containerStatuses:[{imageID:"image",ready:true,restartCount:0}],conditions:[{type:"Ready",status:"True"}]}}
  ]}' )
fixtureAfter=$(jq -c '.items[2].metadata |= (.uid="new" | .name="demo-abc-new")' <<< "$fixtureBefore")
fixtureBefore=$(jq -c "$1" <<< "$fixtureBefore")
case "$reject" in
    new-image) fixtureAfter=$(jq '.items[2].status.containerStatuses[0].imageID="other"' <<< "$fixtureAfter") ;;
    new-owner) fixtureAfter=$(jq '.items[1].metadata.ownerReferences[0].uid="other"' <<< "$fixtureAfter") ;;
    restarted) fixtureAfter=$(jq '.items[2].status.containerStatuses[0].restartCount=1' <<< "$fixtureAfter") ;;
esac
k() {
    case "$*" in
        "-n kube-verdict-test get deployment,replicaset,pod "*)
            if [[ -s $trace ]]; then echo "$fixtureAfter"; else echo "$fixtureBefore"; fi ;;
        delete*)
            echo attempt >> "$trace"
            [[ $* == 'delete --raw=/api/v1/namespaces/kube-verdict-test/pods/demo-abc-xyz --request-timeout=5s -f -' ]] &&
            jq -e '.kind=="DeleteOptions" and .preconditions=={uid:"old",resourceVersion:"42"}' >/dev/null &&
            [[ $reject != conflict ]] ;;
        "-n kube-verdict-test get pods "*) jq '{items:[.items[2]]}' <<< "$fixtureAfter" ;;
        "-n kube-verdict-test exec demo-abc-new -c demo -- /demo-app -check")
            if [[ $reject == partial ]]; then echo '/healthz 200 ok'; else echo "$check_ok"; fi ;;
        *) return 1 ;;
    esac
}
recover_demo candidate-b dep demo-abc-xyz old image
`
	for _, tc := range []struct {
		name, edit, reject string
		deletes            int
		success            bool
	}{
		{"healthy", ".", "no", 1, true},
		{"conflict", ".", "conflict", 1, false},
		{"replacement image changed", ".", "new-image", 1, false},
		{"ownership changed", ".", "new-owner", 1, false},
		{"replacement restarted", ".", "restarted", 1, false},
		{"partial HTTP", ".", "partial", 1, false},
		{"reused name", `.items[2].metadata.uid="other"`, "no", 0, false},
		{"foreign deployment", `.items[0].metadata.uid="other"`, "no", 0, false},
		{"wrong replica set", `.items[2].metadata.ownerReferences[0].uid="other"`, "no", 0, false},
		{"unowned", `del(.items[1].metadata.ownerReferences)`, "no", 0, false},
		{"ambiguous", `.items+=[.items[2]]`, "no", 0, false},
		{"not ready", `.items[2].status.containerStatuses[0].ready=false`, "no", 0, false},
		{"policy drift", `.items[2].spec.containers[0].securityContext.readOnlyRootFilesystem=false`, "no", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trace := t.TempDir() + "/calls"
			t.Setenv("trace", trace)
			t.Setenv("reject", tc.reject)
			cmd := exec.CommandContext(t.Context(), "bash", "-c", script, "recovery-test", tc.edit)
			cmd.Stdin = bytes.NewReader(data)
			out, err := cmd.CombinedOutput()
			calls, readErr := os.ReadFile(trace)
			if readErr != nil && !os.IsNotExist(readErr) {
				t.Fatal(readErr)
			}
			if (err == nil) != tc.success || bytes.Count(calls, []byte("attempt")) != tc.deletes {
				t.Fatalf("delete calls %q, error %v: %s", calls, err, out)
			}
		})
	}
}
