# Import pin release 신뢰·검증 순서

상태: [V1 공급 payload 계약](import-pin-supply-contract.md)의 **기술 검증 계약**이다.
후속 [provider 구현](../architecture/33-import-pin-provider.md)은 외부 anchor/build/report verifier를 명시적으로 받는 전체 검증·불변 snapshot 준비까지다. 실제 승인자·read-only 배포 mount·검증 보고서·실행물 측정·긴급 회수 운영은 미설치다. 문서/정적 CI 성공은 지원 승인 증거가 아니다.

## 외부 신뢰 입력

신뢰된 배포 조립 경계가 다음을 공급한다. request·manifest/evidence/release 자신이 그 입력의 권위가 될 수 없다.
[ADR-0005](../adr/0005-protected-import-pin-installation.md)·[설치/승인 정책](import-pin-installation-policy.md)에서 local 공급과 보호된 exact approval record·실제 build 대조를 확정했다. runtime은 report 원문을 읽지 않고 독립 검토/발행된 tuple을 비교한다. [local installer](../architecture/34-import-pin-installer.md)에서 file/approval decoder·exact verifier를 격리 구현했다. [runtime 연결 설계](import-pin-runtime-integration.md)에 config 후보·startup/신뢰 입력의 책임과 미충족 gate를 정리했다. 실제 parser·config/env·HTTP/Worker 시작 연결은 아직 추가하지 않는다.

| 입력 | 책임 |
|---|---|
| expected release SHA-256 | 검토한 release 원 bytes의 digest를 공급 파일 밖의 보호된 배포 설정에서 전달 |
| artifact byte 공급 | 승인된 read-only 배포 묶음의 SHA→bytes. 사용자 경로·URL·무제한 filesystem 탐색/자동 다운로드 없음 |
| actual build bindings | 실제 배포 producer/reader/Compute 실행물의 immutable artifact digest와 역할. semantic digest·source commit으로 대체하지 않음 |
| verified support report | 별도 검토/실행 경로가 확인한 보고서의 원 SHA와 그 검증 근거. 파일에 적힌 report SHA를 그대로 allowlist로 채우지 않음 |

이 방식의 trust root는 보호된 배포 설정과 그 승인/회수 권한이다. SHA 자체가 서명이나 승인 주체를 증명하는 것은 아니다.
파일과 expected SHA를 동시에 임의 교체할 수 있는 공급 경로는 위 신뢰 조건을 충족하지 못한다.
새 PKI/서명 protocol은 이번에 도입하지 않는다. 실제 배포에서 보호·검토 주체/감사·회수 경로를 입증하기 전 provider를 운영에 연결하지 않는다.

actual build는 Create마다 Compute에 원격 질의하는 값이 아니다. 검토한 immutable 배포 실행물/지원 보고서와 함께 고정한다.
실행 시점에는 원 terms/pin과 **현재 실행 admission**이 요구하는 정확한 Compute 지원/운영 차단을 확인한다.
배포 후 Compute image가 바뀌었다는 사실을 static provider snapshot이 자동 감지하거나 긴급 철회한다고 가정하지 않는다.
혼재/rolling 배포에서 어떤 실행물로 dispatch 가능한지와 재승인/회수 전파는 실제 runtime·운영 수용 범위다.

## 순환 없는 결속

```text
검증 보고서: exact policy/pin/actual terms + 측정 build + 실제 수용 결과
         ↓ 원 report bytes SHA
evidence: profile/policy/원 pin + terms ref + build bindings + report SHA
         ↓ 원 evidence bytes SHA
manifest: default/policyBindings + profile/원 pin + evidence SHA
         ↓ 원 manifest bytes SHA
release: manifest SHA + 전체 profile의 evidence/terms ref
         ↓ 원 release bytes SHA
외부 보호 설정: expected release SHA
```

report가 evidence/manifest/release의 최종 byte SHA를 요구하면 위 그래프가 순환하므로 허용하지 않는다.
report가 검증한 독립 입력과 실제 실행 결과를 audit에 남기고, 완성된 공급 묶음은 release에서 연결한다.
정확한 Schema는 [payload 계약](import-pin-supply-contract.md)을 따른다. metadata를 아카이브한 사실은 승인 권위가 아니다.
release는 배포/audit 제어 metadata이며 원 Session의 최소 출처 필드를 대체하지 않는다.
이번에는 [Origin/archive 후보](import-pin-physical-storage.md)의 SQL·artifact 종류·Session DTO에 새 필드를 적용하지 않았다.
release audit 보존과 Session이 요구하는 manifest/evidence/terms 보관을 분리해 실제 저장/삭제 설계에서 검증한다.

## 검증 순서와 원자 공개

1. 외부 expected SHA와 허용된 공급 경로를 받는다. 전체 파일 개수·deduplicated 합계와 파일별 제한+1 읽기를 적용한다.
2. 모든 원 bytes의 content SHA를 대조한다. release의 SHA를 파일 자신이 알려준 값으로 재계산해 승인하지 않는다.
3. release/manifest/evidence/terms를 strict UTF-8/JSON·depth·literal version·Schema로 검사한다. local Schema ref만 해석한다.
4. 전체 manifest의 profile/policyBindings/default·전체 release profile 집합·참조 closure를 확인한다. 미참조/누락 artifact를 거절한다.
5. 모든 profile의 원 versionSetJSON과 evidence의 exact 결속, N/R-only shape·ADR-085 세 hash를 검증한다. empty/null/Analytics 신규 승인 fallback 없음.
6. snapshot ID/SHA·중복 instrument·전체 terms map·positive plain decimal·8-field wire projection을 검증한다. current/subset 재선택 없음.
7. evidence의 build를 외부 측정 build와, support report를 별도 검증 경로의 승인 근거와 비교한다. 실제 보고서가 해당 조합을 검증했는지 확인한다.
8. 전부 성공한 한 snapshot만 불변 provider 준비 값으로 공개한다. 오류/취소/deadline이면 부분 provider 없이 종료/Close한다.

독립적인 구조/참조 검사 내부의 정확한 첫 실패 순서는 public 계약이 아니다. 파일 식별자/driver·raw JSON/terms를 public 오류 메시지로 노출하지 않는다.
여러 profile이 같은 terms SHA를 공유해도 각 evidence/profile binding은 모두 검증한다.
loader는 읽은 bytes 자체를 검증·보관하여 재개방/파일 교체로 다른 bytes를 준비 값에 넣지 않도록 한다.
원 Session 저장은 현재 namespace/parent/Guard와 원 mapping/출처의 같은 실제 DB Tx를 따른다. 파일/Compute 검증을 그 Tx 안에서 수행하지 않는다.

## 실제 support report의 수용 범위

보고서의 digest 등록만으로 완료되지 않는다. 독립 검증자는 최소 아래 조합과 실행 결과를 확인해야 한다.

- exact policy/profile·ADR-085 세 hash·고정 oracle, producer/reader 실행물과 원 pin/receipt 읽기 의미.
- semantic implementation/version과 실제 Compute image/binary의 대응, N/R bridge의 exact 지원 비교 및 신규 hash 검증.
- 지원 catalog **전체** actual terms와 version map, decimal 원문·기본 scope·wire projection의 실제 consumer 왕복.
- 해당 normalizer/reconstruction의 실제 정상·거절 실행과 결과 검증. synthetic hash 예제·source 열람을 실행 성공으로 해석하지 않음.

현재 Compute bridge는 두 역할에 같은 semantic digest를 요구하고 nested 세 hash를 재계산하지 않는다.
[기존 대응 검토](import-pin-compute-mapping.md)의 관측을 유지하며, 새 static hasher가 통과했다고 Compute 배포가 이를 지원한다고 표시하지 않는다.
독립 보고서 생성 도구/형식·원문 크기/진위·binary 출처 검증과 실제 승인 권한/운영 증거는 남아 있다. [설치 정책](import-pin-installation-policy.md)은 승인 record의 필드/예산·발행 책임을 확정했으며 runtime 보고서 parser는 도입하지 않는다. 이 metadata loader가 untrusted 보고서 원문을 실행하거나 임의 네트워크에서 가져오지 않는다.

## receipt와 장애 경계

정상 known replay는 현재 manifest/release 파일·승인 provider·지원 report/과거 실행 binary·actual terms 공급을 필요로 하지 않는다.
현재 authority/Guard와 원 receipt/읽기 metadata·원 binding 일관성은 확인한다.
실행 지원 종료와 receipt 손상을 혼동하지 않는다. 실제 source/형식이 입증되지 않은 legacy를 새 evidence로 자동 승인/재작성하지 않는다.
조립 실패·신규 policy 미지원·저장 손상/형식 미지원·취소/UNKNOWN은 [기존 오류 경계](import-pin-artifact-supply.md#내부-오류와-자원-계약)를 유지한다.

[지원 후보/관측·구현 순서](import-pin-support-candidate.md)와 [legacy inventory 절차](import-pin-legacy-inventory.md)를 후속 구체화했다. 실제 승인 근거·행별 proof/운영 인계는 남아 있으며, 그 전에 신규 identity와 Origin SQL의 격리 검증을 진행할 수 있다.
이 문서와 [정적 fixture CI](../../.github/workflows/import-pin-supply.yml)는 실제 지원 승인·runtime/HTTP·운영 인계 승인이 아니다. [provider 검증 기록](../../engineering/IMPORT_PIN_PROVIDER_VERIFICATION.md)도 synthetic authority·전용 DB 범위로 읽는다.
