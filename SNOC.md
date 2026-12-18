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
images are pinned to their amd64 manifest digests (Docker Official Images).
Refresh the pins only through a reviewed change and repeat the scans.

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
- https://hub.docker.com/layers/library/alpine/3.24/images/sha256-c26612752c78b18faacd63c7d50f4592c2e7b0f25e0e20e82bd74e465c57ab0d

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
