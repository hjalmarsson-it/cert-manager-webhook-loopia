IMAGE_NAME ?= ghcr.io/hjalmarsson-it/cert-manager-webhook-loopia
IMAGE_TAG ?= local
CHART_DIR := charts/cert-manager-webhook-loopia
OUT ?= .
.PHONY: check test build clean clean-test rendered-manifest.yaml

check:
	go vet ./...
	go vet -tags conformance ./...
	go vet -tags loopia_live ./...
	go test -race -v ./...

# Explicit opt-in; contacts real DNS. Use a disposable zone only.
test:
	eval "$$(sh ./testdata/scripts/fetch-test-binaries.sh --env)" && go test -tags conformance -v .

build:
	docker build --platform linux/amd64 -t "$(IMAGE_NAME):$(IMAGE_TAG)" .

clean: clean-test

clean-test:
	chmod -R u+w testdata/bin 2>/dev/null || true
	rm -rf testdata/bin

rendered-manifest.yaml:
	helm template loopia $(CHART_DIR) --namespace cert-manager \
	    --set-string image.repository=$(IMAGE_NAME) \
	    --set-string image.digest=$(IMAGE_DIGEST) \
	    --set-string allowedZone=$(ALLOWED_ZONE) > "$(OUT)/rendered-manifest.yaml"
