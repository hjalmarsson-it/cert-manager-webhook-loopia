# SNOC fork: installation and DNS safety

This fork accepts only DNS-01 TXT owners in the explicitly configured zone
(`LOOPIA_ALLOWED_ZONE`, Helm `allowedZone`). CNAME delegation outside the zone
is not supported. The solver never deletes whole subdomains. A failed read
prevents writes; both write operations require the API status OK. A single
replica with Recreate updates serializes read/modify operations in one process.

Use a separate Loopia API account with getZoneRecords, addZoneRecord and
removeZoneRecord only. The chart grants get on one named Secret in
certManager.namespace. Neither the chart nor CI creates it. Keep credentials
and environment-specific values outside this public repository.

Normal tests do not contact Loopia:

    go test ./...
    go test -race ./...
    go vet ./...
    go vet -tags conformance ./...
    go vet -tags loopia_live ./...

Live tests require explicit build tags, credentials and a disposable zone.
Do not run them during bootstrap or ordinary CI.

Render the chart with the approved zone, group, worker affinity, resources
and verified image.digest. The upstream staging examples are not part of
bootstrap. Full external DNS and ACME verification is a separate step.

## Build and release

Go 1.27.5 is used by both CI and the linux/amd64 Docker build. The base
builder image is pinned to its amd64 manifest digest (Docker Official Images).
The runtime is scratch (no distribution or package manager), containing only the
static Go executable and the builder's CA certificate bundle. Refresh the
builder pin only through a reviewed change and repeat the scans.

- Open a PR; the test workflow performs offline tests, race detection,
  vet, govulncheck, chart lint/render, container build and Trivy scan.
- Review all findings; HIGH/CRITICAL image findings block publication,
  including unfixed findings. No automatic CVE exceptions.
- After merge and green CI, tag the approved main commit:
  `git tag -a v1.0.0-snoc.1 -m "SNOC first release"` and
  `git push origin v1.0.0-snoc.1`.
- The release workflow repeats CI, builds and scans the image before
  pushing its explicit version to GHCR. It does not publish latest or
  publish on branch pushes. Never reuse version tags.
- Confirm the package is public and record the immutable registry digest
  and source commit in the private infrastructure repository.
- Keep environment-specific Helm values in that repository. Use the chart
  from the exact reviewed source revision, not an upstream chart release.
- The initial API deployment has no real credential Secret or ACME Issuer.

Base image evidence:
- https://hub.docker.com/layers/library/golang/1.27.5-alpine3.24/images/sha256-36cfc34f83827376c65008785f9be4be7928cfc9ac6c211f891b5380c15e4f5c

Loopia documents the return values of the three allowed API methods:
https://support.loopia.com/wiki/getzonerecords/
https://support.loopia.com/wiki/addzonerecord/
https://support.loopia.com/wiki/removezonerecord/
An empty list is treated as an absent record; an API error is never
treated as absence. Actual behavior for a previously nonexistent subdomain
must be verified during the separately approved live DNS test.

CI note: govulncheck v1.1.4 panicked in x/tools v0.29.0 on Go 1.27.5
during run 50350123564 (unexpected expr: *ast.KeyValueExpr). Use the
upstream golang/vuln commit 039e9e7ff8de846d324f0c5d818718b35cb10194
(2026-12-10), which uses x/tools v0.54.0. This pin applies to the scanner
only; it does not change application dependencies. Source-mode scanning
remains mandatory. Confirm compatibility in the next CI run.

### Dependency security remediation (2026-12-18)
Source scan run 50351647757 identified nine symbol-level advisories:
GO-2026-7051, GO-2026-6975, GO-2026-6974, GO-2026-6617,
GO-2026-6612, GO-2026-6611, GO-2026-6610, GO-2026-6603 and
GO-2026-6505. Two package-level and three module-level findings were also
reported without identified calls to vulnerable symbols.

The targeted update requests x/net v0.64.0 and affected OpenTelemetry
modules v1.47.0. Go selected the associated transitive versions via
explicit go get, go mod tidy and go mod verify in read-only resolver
workflow run 50359445761. That run completed successfully; its generated
go.mod and go.sum are committed without manual checksum editing. The
temporary resolver workflow is removed. Cert-manager and Kubernetes module
versions remain unchanged. The normal CI and image vulnerability gates
must pass on the new revision; no advisories are waived.

### Minimal runtime and CI action maintenance (2026-12-18)
CI run 50366806672 passed source analysis (zero called vulnerable symbols),
Helm lint/render, container build and the restricted help-command smoke
test. Trivy reported zero HIGH/CRITICAL findings in the Go binary and
13 HIGH findings in Alpine OS packages, covering five distinct CVEs
(CVE-2026-124747, CVE-2026-140044, CVE-2026-38754, CVE-2026-107494,
CVE-2026-124709). Since the CGO-disabled executable has no need for those
packages, replace the Alpine runtime stage with scratch. Keep the CA bundle,
numeric non-root user and immutable builder pin. The image remains subject
to the same mandatory Trivy HIGH/CRITICAL gate; no exclusions are introduced.
CI additionally checks the exported runtime file inventory. Kubernetes
APIService readiness and actual TLS operation remain separate deployment
verification gates; --help is not a full runtime test.

Upgrade checkout to v7.0.1, setup-go to v7.1.0 and setup-helm to v5.1.0
using exact upstream commit pins; their action metadata declares Node.js 24.

CI run 50371307301 exposed a false positive in the container export
inventory check: Docker inserted runtime files including etc/mtab and
dev/console. Validate the actual saved image layers instead, requiring
exactly the executable and CA bundle as nonempty regular files, rejecting
additional files, links, whiteouts and duplicate entries. The restricted
container smoke test and Trivy gate are unchanged.

### Release SBOM and documentation-only CI filtering

Main CI run 50375970848, attempt 2, passed all checks at
7093c62f4256de040e76536b4aa7953c796d4dd0 after a transient GitHub
connection error during Trivy installation. No source changes were needed.

Changes limited to Markdown files skip automatic branch and PR test
workflows. All other changes still trigger tests. Manual dispatch and
the mandatory reusable test workflow for release tags are unchanged.
If branch protection later requires the test status check, revisit this
filter: GitHub leaves path-filtered workflow checks pending.

For each release, generate CycloneDX JSON with the installed Trivy from
the same local image that passed the mandatory HIGH/CRITICAL scan, before
pushing it. Publish sbom.cdx.json, image-digest.txt and SHA256SUMS as GitHub
Release assets only after the registry digest is established. The publish
job needs contents: write for this purpose; tests retain contents: read.
The SBOM is a component inventory, not a replacement for vulnerability
scanning. The digest file identifies the released image; checksums verify
the two files, not publisher authenticity. If asset publication fails after
the image was pushed, do not overwrite or reuse the image tag; verify the
existing digest and recover assets separately or issue a new version.
