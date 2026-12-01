# Review evidence for open-component-model/open-component-model#4460

Reviewed head: `99b41f1c0ef07fbec614643d5fd23eee2377f534` (merge base `10dc5bb8277d84fcfe558d7dbf16ed0344e20229`).
Every test/script asserts the correct behavior: it fails on the reviewed head and passes once fixed.

| ID | Severity | Category | Location | Claim | Head | Base | How to run |
| --- | --- | --- | --- | --- | --- | --- | --- |
| F1 | minor | correctness | .github/actions/website-npm-ci/action.yml:45 | Cache-miss path depends on the hugo-extended postinstall, which the declared npm 12 blocks (latent) | reproduced | not-reproduced | `bash .review/pr-4460/F1-npm12-cache-miss.sh` |
