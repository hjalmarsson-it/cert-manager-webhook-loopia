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
