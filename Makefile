SHELL := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c
.ONESHELL:
.DEFAULT_GOAL := help

# Linux/amd64 release artifacts. Update each version and checksum together.
GO_VERSION := 1.27.5
KIND_VERSION := v0.33.0
KUBECTL_VERSION := v1.36.8
KUBEBUILDER_VERSION := v4.15.0
CONTROLLER_GEN_VERSION := v0.21.0
KYVERNO_VERSION := v1.20.0
KYVERNO_ARCHIVE_SHA := 06b8f3ca7b5626473be8fb4d343ad54ab84e317142766f72420e7d44b80942e2
KYVERNO_SHA := 26054ccd42f4f1ed0b0cc3187c0907148884f2f30b93e69849a782e6714ef488
KUBEBUILDER_SHA := 9632ba818c35e10d9664f19090972ee5d667bdffbf4b83c34e8374c5e846afa2
CONTROLLER_GEN_SHA := 3ec7994b7a41515a7ad8aef8e517429c0a78060df59d5587ac8662db6a8b035f
GO_SHA := 174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91
KIND_SHA := aee6151561422756b764a4ae28e7f44cda5af5a9eead3cc9985112b1de8d8e0d
KUBECTL_SHA := ce77dd448bc306a1dee7b5913fa805b2dd1d6039340b8032b17be1b1c0c79f4d

export GOTOOLCHAIN := local
export GOCACHE := $(CURDIR)/.tools/go-build
export GOMODCACHE := $(CURDIR)/.tools/go-mod
export PATH := $(CURDIR)/.tools/go/bin:$(PATH)
GO := .tools/go/bin/go
KIND := .tools/bin/kind
KUBECTL := .tools/bin/kubectl
KUBEBUILDER := .tools/bin/kubebuilder
CONTROLLER_GEN := .tools/bin/controller-gen
DEMO_IMAGE := kube-verdict-demo:local

.PHONY: verify-chart review check-review
.PHONY: help tools prerequisites install-tools verify-tools versions doctor run test test-verdict image test-image test-sandbox test-patches validate runner controller test-e2e test-handoff generate verify-api test-api
.PHONY: kyverno-cli finding test-kyverno propose test-proposals test-feedback test-feedback-guards test-comparison test-load test-recovery test-resources test-full

help:
	@printf '%s\n' \
	  'make tools         Install and verify pinned tools under .tools/ (Linux amd64)' \
	  'make verify-tools  Check local files and expected versions offline' \
	  'make versions      Show project tool versions' \
	  'make doctor        Check prerequisites, local tools, Docker CLI and disk space' \
	  'make run           Start the demo on http://127.0.0.1:8080/healthz' \
	  'make test          Run Go tests' \
	  'make test-verdict  Show decisions for local evidence fixtures (no cluster)' \
	  'make kyverno-cli   Install and verify the local Kyverno CLI' \
	  'make finding       Show the Kyverno finding for the demo baseline' \
	  'make test-kyverno  Check the demo and security variations with Kyverno and jq (no cluster)' \
	  'make propose       Render a local demo proposal from stdin as Deployment JSON' \
	  'make test-proposals  Verify proposal restrictions and both generated candidates offline' \
	  'make image         Build the demo with the local Docker engine' \
	  'make test-image    Build and test three filesystem configurations' \
	  'make test-sandbox  Verify isolation in a disposable local Kind cluster' \
	  'make validate      Evaluate live demo patches in a disposable Kind cluster' \
	  'make test-patches  Check that the demo reproduces A=FAIL and B=PASS' \
	  'make test-feedback  Test one evidence-driven revision in a disposable Kind cluster' \
	  'make test-feedback-guards  Reject three invalid revisions in fresh Kind clusters' \
	  'make test-comparison  Compare one attempt and one permitted revision in fresh Kind clusters' \
	  'make review        Run the full demo on committed manifests and draft a local review' \
	  'make check-review RUN=kv-...  Check a local review against HEAD and its evidence' \
	  'make test-full     Decide on B using policy, function, load, resources and Pod recovery' \
	  'make test-load     Compare baseline and B under a fixed local HTTP workload in Kind' \
	  'make test-resources  Compare server CPU per request and sampled RSS under the same load' \
	  'make test-recovery  Time baseline and B recovery after deleting one demo Pod each in Kind' \
	  'make test-e2e      Compare fixed and generated patches, then check three failure cases' \
	  'make generate      Regenerate the ValidationRun CRD and Go deep copies' \
	  'make verify-api    Check generated files without modifying them' \
	  'make test-api      Validate the API in a disposable Kind cluster' \
	  'make controller    Build the ValidationRun controller' \
	  'make verify-chart  Lint and render the local Helm chart offline' \
	  'make test-handoff  Test Helm, RBAC, restarts and cancellation in Kind'

generate: verify-tools
	$(CONTROLLER_GEN) object crd paths=./api/... output:crd:dir=config/crd/bases

verify-api: verify-tools
	@stage=$$(mktemp -d .tools/api.XXXXXXXX)
	trap 'rm -rf -- "$$stage"' EXIT
	$(CONTROLLER_GEN) object crd paths=./api/... output:dir="$$stage"
	diff -u api/v1alpha1/zz_generated.deepcopy.go "$$stage/zz_generated.deepcopy.go"
	diff -u config/crd/bases/kubeverdict.fahrimert.github.io_validationruns.yaml "$$stage/kubeverdict.fahrimert.github.io_validationruns.yaml"

test-api: verify-api
	@command -v jq >/dev/null
	timeout 600 bash test/sandbox/run.sh api

run:
	$(GO) run ./cmd/demo-app

test:
	$(GO) test ./...

test-verdict:
	$(GO) test -v -count=1 ./internal/validation

kyverno-cli: prerequisites
	@mkdir -p .tools/bin
	if ! printf '%s  %s\n' "$(KYVERNO_SHA)" .tools/bin/kyverno | sha256sum --check --status 2>/dev/null; then
	  stage=$$(mktemp -d .tools/kyverno.XXXXXXXX)
	  trap 'rm -rf -- "$$stage"' EXIT
	  curl --proto '=https' --fail --silent --show-error --location --connect-timeout 15 --max-time 300 --retry 2 \
	    -o "$$stage/cli.tar.gz" "https://github.com/kyverno/kyverno/releases/download/$(KYVERNO_VERSION)/kyverno-cli_$(KYVERNO_VERSION)_linux_x86_64.tar.gz"
	  printf '%s  %s\n' "$(KYVERNO_ARCHIVE_SHA)" "$$stage/cli.tar.gz" | sha256sum --check --status
	  tar -xzf "$$stage/cli.tar.gz" -C "$$stage" kyverno
	  printf '%s  %s\n' "$(KYVERNO_SHA)" "$$stage/kyverno" | sha256sum --check --status
	  chmod 755 "$$stage/kyverno"
	  mv -T "$$stage/kyverno" .tools/bin/kyverno
	fi

finding: kyverno-cli
	@$(GO) run ./cmd/finding

propose:
	@$(GO) run ./cmd/propose

test-proposals:
	$(GO) test -count=1 -v ./internal/proposal

test-kyverno: kyverno-cli
	@command -v jq >/dev/null || { echo 'Install jq to check the demo security settings.' >&2; exit 1; }
	$(GO) test -count=1 -v -tags=integration ./cmd/finding ./internal/kyverno

image:
	docker --host unix:///var/run/docker.sock build --network=none -f build/demo-app/Dockerfile -t $(DEMO_IMAGE) .

test-image: image
	bash build/demo-app/test-image.sh $(DEMO_IMAGE)

test-sandbox: verify-tools
	bash test/sandbox/run.sh

runner: verify-tools kyverno-cli
	@command -v jq >/dev/null || { echo 'Install jq to inspect live Pods.' >&2; exit 1; }
	$(GO) build -o .tools/bin/finding ./cmd/finding
	$(GO) build -o .tools/bin/runner ./cmd/runner

validate test-patches: runner
	@.tools/bin/runner $(if $(filter test-patches,$@),-expect-demo)

.PHONY: proposal-cli
proposal-cli: verify-tools
	$(GO) build -o .tools/bin/propose ./cmd/propose

test-feedback: runner proposal-cli
	.tools/bin/runner -feedback -expect-demo

test-feedback-guards: runner proposal-cli
	$(GO) test -tags=kind -count=1 -timeout=50m -v -run '^TestKindRejectedRevisions$$' ./cmd/runner

test-comparison: runner proposal-cli
	.tools/bin/runner -compare-feedback

review: runner
	.tools/bin/runner -review

check-review:
	$(GO) run ./cmd/runner -check-review "$$RUN"

test-full: runner
	.tools/bin/runner -test-full

test-load: runner
	.tools/bin/runner -test-load

test-resources: runner
	.tools/bin/runner -test-resources

test-recovery: runner
	.tools/bin/runner -test-recovery

test-e2e: runner proposal-cli
	bash test/e2e/run.sh

controller: verify-tools
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags="-s -w" -o .tools/bin/controller ./cmd/controller

verify-chart:
	bash test/operator/chart.sh

test-handoff: verify-chart controller runner verify-api
	bash test/operator/controller_test.sh
	timeout 1200 bash test/sandbox/run.sh control

prerequisites:
	@[[ "$$(uname -sm)" == "Linux x86_64" ]] || { echo 'Expected Linux amd64' >&2; exit 1; }
	for cmd in curl tar gzip sha256sum mktemp; do
	  command -v "$$cmd" >/dev/null || { echo "Missing $$cmd" >&2; exit 1; }
	done

install-tools: prerequisites
	@mkdir -p .tools/bin
	stage=$$(mktemp -d .tools/install.XXXXXXXX)
	trap 'rm -rf -- "$$stage"' EXIT
	download() {
	  echo "Downloading $$1"
	  curl --proto '=https' --fail --silent --show-error --location \
	    --connect-timeout 15 --max-time 300 --retry 2 --output "$$stage/$$1" "$$2"
	  printf '%s  %s\n' "$$3" "$$stage/$$1" | sha256sum --check
	}
	if [[ ! -d .tools/go ]]; then
	  download go.tar.gz "https://go.dev/dl/go$(GO_VERSION).linux-amd64.tar.gz" "$(GO_SHA)"
	  tar -xzf "$$stage/go.tar.gz" -C "$$stage"
	  (cd "$$stage/go" && sha256sum bin/go bin/gofmt > .bin.sha256)
	  mv -T "$$stage/go" .tools/go
	fi
	install_cli() {
	  if printf '%s  %s\n' "$$3" ".tools/bin/$$1" | sha256sum --check --status 2>/dev/null; then
	    return
	  fi
	  download "$$1" "$$2" "$$3"
	  chmod 755 "$$stage/$$1"
	  mv -T "$$stage/$$1" ".tools/bin/$$1"
	}
	install_cli kind "https://github.com/kubernetes-sigs/kind/releases/download/$(KIND_VERSION)/kind-linux-amd64" "$(KIND_SHA)"
	install_cli kubectl "https://dl.k8s.io/release/$(KUBECTL_VERSION)/bin/linux/amd64/kubectl" "$(KUBECTL_SHA)"
	install_cli kubebuilder "https://github.com/kubernetes-sigs/kubebuilder/releases/download/$(KUBEBUILDER_VERSION)/kubebuilder_linux_amd64" "$(KUBEBUILDER_SHA)"
	install_cli controller-gen "https://github.com/kubernetes-sigs/controller-tools/releases/download/$(CONTROLLER_GEN_VERSION)/controller-gen-linux-amd64" "$(CONTROLLER_GEN_SHA)"

# Share the same offline checks after installation and on demand.
tools: install-tools
tools verify-tools:
	@[[ -d .tools/go ]] || { echo 'Missing Go installation. Run make tools.' >&2; exit 1; }
	(cd .tools/go && sha256sum --check .bin.sha256) || {
	  echo 'Invalid Go installation. Move .tools/go aside and run make tools.' >&2
	  exit 1
	}
	printf '%s  %s\n' "$(KIND_SHA)" "$(KIND)" "$(KUBECTL_SHA)" "$(KUBECTL)" | sha256sum --check
	printf '%s  %s\n' "$(KUBEBUILDER_SHA)" "$(KUBEBUILDER)" "$(CONTROLLER_GEN_SHA)" "$(CONTROLLER_GEN)" | sha256sum --check
	$(GO) version | grep -Fx 'go version go$(GO_VERSION) linux/amd64' || {
	  echo 'Expected Go $(GO_VERSION). Move .tools/go aside and run make tools.' >&2
	  exit 1
	}
	$(KIND) version | grep -F 'kind $(KIND_VERSION) '
	$(KUBECTL) version --client --kubeconfig=/dev/null | grep -Fx 'Client Version: $(KUBECTL_VERSION)'

versions:
	@$(GO) version
	$(KIND) version
	$(KUBECTL) version --client --kubeconfig=/dev/null
	$(KUBEBUILDER) version
	$(CONTROLLER_GEN) --version

doctor: prerequisites verify-tools
	@docker --version
	df -h .
