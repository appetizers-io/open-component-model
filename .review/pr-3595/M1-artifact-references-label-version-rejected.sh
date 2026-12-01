#!/usr/bin/env bash
# ADR 0034 decision 5: the config resource carries ocm.software/artifact-references with version v1alpha1
# (the spec requires exactly that version). The v2 constructor schema only allows ^v[0-9]+$.
source "$(dirname "$0")/common.sh"
mkdir config && echo '#cloud-config' > config/user-data && printf 'QFI\xfb' > disk.qcow2
cat > cc.yaml <<'YAML'
components:
  - name: acme.org/vm/ubuntu-noble
    version: 24.4.1
    provider: {name: acme.org}
    resources:
      - name: disk
        type: VirtualMachineImage
        version: 24.4.1
        input: {type: File, path: ./disk.qcow2, mediaType: application/vnd.ocm.software.vm.disk.qcow2.v1}
      - name: config
        type: VirtualMachineConfig
        version: 24.4.1
        labels:
          - name: ocm.software/artifact-references
            version: v1alpha1
            signing: true
            value:
              - identity: {name: disk, version: 24.4.1}
        input: {type: Dir, path: ./config, mediaType: application/vnd.ocm.software.vm.config.v1+tar}
YAML
if out=$("$OCM" add cv --repository ./ctf --constructor cc.yaml 2>&1); then echo "OK: ADR example constructs"; exit 0; fi
if grep -q "'v1alpha1' does not match pattern" <<<"$out"; then
  grep "v1alpha1" <<<"$out"; echo "REPRODUCED: constructor rejects the spec-mandated label version v1alpha1"; exit 1
fi
echo "$out"; exit 2
