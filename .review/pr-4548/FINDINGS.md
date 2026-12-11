# Review evidence for open-component-model/open-component-model#4548

Reviewed head: `453c9de4609361c0e1d376212d40253db7d221b8` (merge base `586365c8839c7a376ce2b6ed8c29b0d38973a5bc`).
Every test/script asserts the correct behavior: it fails on the reviewed head and passes once fixed.

| ID | Severity | Category | Location | Claim | Head | Base | How to run |
| --- | --- | --- | --- | --- | --- | --- | --- |
| F1 | minor | correctness | bindings/go/constructor/construct.go:217 | creationTime is validated per component, so other components of the same file are written before the failure (base does not validate creationTime at all, so the test fails there because no error is returned) | reproduced | reproduced | `cd bindings/go && go test -count=1 -run '^TestReviewPR4548_F1_InvalidCreationTimeWritesNoComponentVersion$' ./constructor` |
| F2 | nit | correctness | bindings/go/constructor/construct.go:287 | time.Parse(time.RFC3339) accepts three forms that are not RFC 3339 (base does not validate creationTime at all, so the test fails there because no error is returned) | reproduced | reproduced | `cd bindings/go && go test -count=1 -run '^TestReviewPR4548_F2_NonRFC3339CreationTimeIsRejected$' ./constructor` |
