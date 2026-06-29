IMG ?= pulse:dev

.PHONY: build run fmt vet docker kind-up load deploy status logs port-forward smoke kind-down clean

build: ## Compile the binary to ./bin/pulse
	go build -o bin/pulse ./cmd/server

run: ## Run the service locally on :8080
	go run ./cmd/server

fmt: ## Format the code
	gofmt -w .

vet: ## Static checks
	go vet ./...

docker: ## Build the container image
	docker build -t $(IMG) .

kind-up: ## Create the local kind cluster
	kind create cluster --config deploy/kind-config.yaml

load: docker ## Load the local image into the kind cluster
	kind load docker-image $(IMG) --name pulse

deploy: ## Apply the Kubernetes manifests
	kubectl apply -f deploy/k8s/

status: ## Show pods and the service
	kubectl get pods,svc -l app=pulse

logs: ## Tail logs from all pulse pods
	kubectl logs -l app=pulse -f --max-log-requests=10

port-forward: ## Expose the service at localhost:8080
	kubectl port-forward svc/pulse 8080:80

smoke: ## Hit each endpoint once (run after port-forward)
	@curl -s localhost:8080/ ; echo
	@curl -s localhost:8080/healthz ; echo
	@curl -s localhost:8080/readyz ; echo
	@curl -s localhost:8080/work ; echo

kind-down: ## Delete the kind cluster
	kind delete cluster --name pulse

clean: ## Remove build artifacts
	rm -rf bin/
