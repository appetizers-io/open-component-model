# Review evidence for open-component-model/open-component-model#4650

Reviewed head: `46c1ef4bb66e038c1c678a5eda74d6a7b73443f9` (merge base `2d6990608af5b7272cdbd03720cf27b6995c9f09`).
Every test/script asserts the correct behavior: it fails on the reviewed head and passes once fixed.

| ID | Severity | Category | Location | Claim | Head | Base | How to run |
| --- | --- | --- | --- | --- | --- | --- | --- |
| F1 | minor | correctness | bindings/go/plugin/manager/registries/credentialplugin/registry.go:105 | Second valid direct typed credential on a consumer now breaks entire credential graph build | reproduced | not-reproduced | `cd bindings/go && go test -count=1 -run '^TestReviewPR4650_F1_MultipleTypedCredentialsOnOneConsumer$' ./cli/cmd/setup` |
