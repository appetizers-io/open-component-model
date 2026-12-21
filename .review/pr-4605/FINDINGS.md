# Review evidence for open-component-model/open-component-model#4605

Reviewed head: `a9aa7cdb3d7b7cf8f963eb55f49ba1d849fbed60` (merge base `f49907c7d38f5bb168971d855a50dd6cd3234a0c`).
Every test/script asserts the correct behavior: it fails on the reviewed head and passes once fixed.

| ID | Severity | Category | Location | Claim | Head | Base | How to run |
| --- | --- | --- | --- | --- | --- | --- | --- |
| F1 | major | correctness | bindings/go/internal/telemetry/telemetry.go:27 | telemetry.Init clobbers OTEL_SERVICE_NAME, OTEL_RESOURCE_ATTRIBUTES, and empty-name SDK fallback | reproduced | inconclusive | `cd bindings/go && go test -count=1 -run '^TestReviewPR4605_F1_EnvOverridesServiceResource$' ./internal/telemetry` |
| F2 | major | correctness | bindings/go/cli/cmd/transfer/component-version/cmd.go:219 | startTransferSpan leaks credentials from non-scheme OCM references in ocm.transfer.source/target | reproduced | inconclusive | `cd bindings/go && go test -count=1 -run '^TestReviewPR4605_F2_TransferSpanRedactsCredentialsWithoutScheme$' ./cli/cmd/transfer/component-version` |
| F3 | major | correctness | bindings/go/internal/telemetry/redact.go:11 | RedactText stops at apostrophe in URL path, leaving query credentials unredacted | reproduced | inconclusive | `cd bindings/go && go test -count=1 -run '^TestReviewPR4605_F3_RedactTextApostropheInURL$' ./internal/telemetry` |
| F4 | minor | correctness | bindings/go/internal/telemetry/telemetry.go:79 | telemetry.Setup discards Init's shutdown function and relies on global TracerProvider type assertion | reproduced | inconclusive | `cd bindings/go && go test -count=1 -run '^TestReviewPR4605_F4_SetupShutdownStopsOwnProvider$' ./internal/telemetry` |
| F5 | major | house-style | bindings/go/oci/transformer/add_component_version.go:8 | gci import grouping violations fail CI/golangci-lint (bindings/go, linux) and CI/Completion | reproduced | not-reproduced | `bash .review/pr-4605/F5-gci-import-order.sh` |
