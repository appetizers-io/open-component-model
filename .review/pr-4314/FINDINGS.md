# Review evidence for open-component-model/open-component-model#4314

Reviewed head: `970baee840139e87fa7c43bb455a1db0b6c72120` (merge base `0bf93b8533ea2c454060a2dd83c8dfb21707c4a1`).
Every test/script asserts the correct behavior: it fails on the reviewed head and passes once fixed.

| ID | Severity | Category | Location | Claim | Head | Base | How to run |
| --- | --- | --- | --- | --- | --- | --- | --- |
| F1 | major | correctness | bindings/go/transfer/internal/transfer_to_local_blob.go:35 | isRepeatableWgetVerb accepts lowercase "get" but wget/internal/download treats it as non-repeatable | reproduced | inconclusive | `cd bindings/go && go test -count=1 -run '^TestReviewPR4314_F1_LowercaseGetVerbNotRepeatable$' ./transfer/internal` |
| F2 | minor | correctness | bindings/go/transfer/internal/transfer_to_local_blob.go:108 | TransferToLocalBlob silently ignores GetResourceCredentialConsumerIdentity errors | reproduced | inconclusive | `cd bindings/go && go test -count=1 -run '^TestReviewPR4314_F2_ConsumerIdentityErrorNotSwallowed$' ./transfer/internal` |
