# Import pin 공급 검증과 불변 provider

상태: [공급 V1](../design/import-pin-supply-contract.md)의 전체 검증과 policy 선택을 **격리 구현**했다.
실제 승인 release·측정 실행물·독립 지원 보고서·배포 installer는 공급하지 않았다. 후속 [ADR-0005](../adr/0005-protected-import-pin-installation.md)·[설치/승인 정책](../design/import-pin-installation-policy.md)은 확정됐으며 installer 구현/운영 수용과 구분한다.
[검증 기록](../../engineering/IMPORT_PIN_PROVIDER_VERIFICATION.md)과 [신뢰 계약](../design/import-pin-release-verification.md)을 함께 읽는다.

## 조립과 책임

```text
보호된 조립: expected release SHA + 허용 SHA inventory + byte opener
            + 측정 build bindings + 독립 support verifier
       ↓ 명시적 NewImportPinResolver(유한 deadline)
전체 공급 검증 → 한 immutable provider → ResolvePins 함수
       ↓ 별도 요청 Context
기존 NewImportCreator → 선택한 Native profile 준비 → 기존 접수 Tx
```

| 위치 | 책임 |
|---|---|
| [모듈 root](../../internal/modules/tradingrecord/importing.go) | ImportPinSupplyOptions와 NewImportPinResolver 공개. 상세 조립은 internal/composition에 위임 |
| [composition/import_supply.go](../../internal/modules/tradingrecord/internal/composition/import_supply.go) | 검증한 provider의 Resolve 함수 반환. 실패 시 resolver 없음; 안전한 기존 오류로 번역 |
| [공개 값](../../internal/modules/tradingrecord/contract/importcreate/pin_supply.go) | 측정 build와 support 검증 tuple. Domain/SQL/Schema SDK 타입은 노출하지 않음 |
| [provider.go](../../internal/modules/tradingrecord/internal/adapter/outbound/importpins/provider.go) | 전체 준비·외부 신뢰 입력·독립 report 검증·불변 policy 선택 |
| [supply_bundle.go](../../internal/modules/tradingrecord/internal/adapter/outbound/importpins/supply_bundle.go) | 제한된 SHA→bytes 읽기, 전체 profile closure·build·Native binding·archive 공유 |
| [supply_json.go](../../internal/modules/tradingrecord/internal/adapter/outbound/importpins/supply_json.go) | strict JSON/자원 검사와 고정 JSON Schema 검증 |
| [supply_terms.go](../../internal/modules/tradingrecord/internal/adapter/outbound/importpins/supply_terms.go) | actual descriptor·양수 decimal·snapshot 간 같은 instrument/version의 8-field 일치 |

기존 importpins package 안에서 책임별 파일로 나눴다. Domain/Application에 file loader나 공급 SDK를 넣지 않으며
새 계층별 module.go·일반 DI container·CRUD Port를 만들지 않는다. Tx Runner/Store/SQL은 변경하지 않는다.

## 준비와 요청의 수명

NewImportPinResolver는 자동 startup hook이 아니다. 호출자가 유한 deadline의 Context와 보호된 의존성을 명시적으로 전달한다.
OpenArtifact는 SHA inventory key만 받으며 사용자 경로/URL을 받지 않는다. opener가 실제 어떤 경로를 허용하고
read-only artifact와 외부 anchor를 어떻게 보호할지는 배포 installer의 책임으로 남아 있다.

OpenArtifact는 Open과 Read 중 Context를 준수하고 Close가 자원을 신속히 해제하도록 구현해야 한다.
VerifySupport도 같은 deadline을 준수해야 한다. loader는 Read 전후·검증 단계·verifier 전후에 취소를 확인하지만,
임의의 blocking reader/Close/verifier를 강제로 중단시키는 goroutine wrapper를 만들지 않는다.
유한 Context를 전달한 사실만으로 비협조적 외부 구현의 wall-clock 상한이 보장되지는 않는다.

각 고유 SHA는 제한+1 bytes까지만 읽고 Close한 뒤 검증한다. 역할별 byte/depth·profile/binding 16개·instrument 128개·
고유 artifact 34개와 deduplicated 2 MiB 예산은 [V1 계약](../design/import-pin-supply-contract.md#자원-예산과-읽기-책임)을 따른다.
읽은 원 bytes와 SHA를 묶어 보관하며 검사 뒤 재개방하지 않는다. 실패하면 부분 provider를 반환하지 않는다.

준비가 끝나면 provider는 opener/verifier·준비 Context를 보유하지 않는다. Resolve는 default 또는 exact policy binding만
선택하고 파일/네트워크/DB I/O 없이 작은 값과 immutable string을 반환한다. 알 수 없는 policy에는 기존 VersionUnavailable을 반환하며 fallback하지 않는다.
caller가 inventory·원 byte buffer·반환 값의 Origin을 바꿔도 내부 snapshot은 변하지 않는다. 읽기 전용 동시 Resolve를 허용한다.
hot reload·current catalog 재선택·Create마다 Compute 지원 질의는 추가하지 않았다.

이는 전체 Create가 zero-copy라는 뜻은 아니다. 기존 [Native 준비 bridge](32-import-native-admission.md)는
선택한 profile의 bounded metadata/archive를 다시 검증·복사한다. provider 준비 중에도 parser/Schema와 archive 생성의
임시 할당이 발생한다. 공유 SHA의 보관을 합쳤지만 전체 heap peak·동시 요청 메모리/처리량을 측정한 결과는 아니다.

## Schema와 identity

기술 shape의 정본은 docs/design의 네 V1 JSON Schema다. [생성 script](../../scripts/generate-import-pin-schemas.py)가
[정적 Go 데이터](../../internal/modules/tradingrecord/internal/adapter/outbound/importpins/supply_schema_gen.go)를 만들며 runtime은
repository 파일·Python을 읽지 않는다. `python -B scripts/generate-import-pin-schemas.py --check`와 Go 단위 검사가 drift를 검출한다.
배포 승인 artifact 자체를 실행 binary에 embed하지 않는다. evidence가 그 binary SHA를 참조하면 순환 commitment가 생긴다.

Schema validator는 [jsonschema/v6 v6.0.3](https://pkg.go.dev/github.com/santhosh-tekuri/jsonschema/v6@v6.0.3)의
Draft 2020-12 구현을 고정했다. compiler에는 생성한 resource와 SDK의 내장 metaschema만 사용하며, 후속 [34번 installer](34-import-pin-installer.md)는 별도 approval Schema까지 총 다섯 개를 사용한다.
외부 URL/file loader는 명시적으로 거절한다. [라이브러리 source](https://github.com/santhosh-tekuri/jsonschema/tree/v6.0.3)를 참조한다.
Schema 전에 UTF-8/BOM·decoded 중복 key·surrogate·trailing JSON·depth·literal 숫자/개수 예산을 검사한다.
float64로 precision/금액을 변환하거나 거대한 exponent를 연산하지 않는다.

release/manifest의 **모든** profile과 policy/default·evidence/terms 참조 closure를 검사한다. 미선택 profile도 검증하며
미참조/누락 artifact·동일 evidenceID/snapshotID의 다른 SHA·같은 instrument/version의 다른 descriptor를 거절한다.
기존 Native identity/BindNative를 재사용하여 N/R-only shape·ADR-085 세 hash·원 pin과 policy/terms의 결속을 검증한다.
decimal spelling·원 JSON bytes를 보존하고 새 hash field나 Context wire를 추가하지 않는다.

## 외부 신뢰와 receipt

expected release SHA와 실제 producer/reader/Compute build SHA는 공급 파일 밖의 신뢰된 조립에서 받아야 한다.
VerifySupport는 profile·5개 policy·원 VersionSetJSON·terms ID/SHA·build 3종·report SHA의 **정확한 tuple**을
독립적으로 검증한 보고서/실행 근거에 대조한다. release에서 복사한 report SHA allowlist나 항상 nil을 반환하는 함수는 실제 승인 구현이 아니다.
보고서 tuple에 완성 evidence/manifest/release SHA를 요구하지 않아 순환 없는 결속을 유지한다.

현재 테스트는 synthetic authority와 파일만 사용한다. 실제 전체 catalog/Compute 실행·보고서 원문/진위·승인자/회수 경로·
실행물 측정 도구는 [후속 gate](../design/import-pin-support-candidate.md#실제-공급-근거의-준비-상태)다.
generic Schema가 settlementAsset 문자열을 허용한다는 사실을 현재 Compute의 USDT 외 지원으로 해석하지 않는다.
기존 synthetic hash fixture를 실제 배포 지원 profile로 승격하지 않는다.

내부 schema/trust/I/O 오류는 root에서 기존 Unavailable로 감춘다. Context 취소/deadline은 유지하며 public code/status를 추가하지 않는다.
정상 원 receipt replay는 현재 공급 파일·provider·actual terms·과거 binary를 다시 요구하지 않는다.
현재 authority/Guard·원 읽기 metadata 검증과 [32번의 replay-only 복구](32-import-native-admission.md)는 유지한다.

## 연결 전 남은 범위

local installer의 격리 구현은 [34번](34-import-pin-installer.md)을 따른다. 실제 승인 artifact/지원 report·측정 실행물과 보호된 운영 설치, config/env·readiness/startup·HTTP/Worker 연결은 별도다.
legacy 행별 proof/decoder·대상 DB history/migration·전체 writer/UNKNOWN/삭제/복원 수용·Core TR writer 중단/운영 인계도 완료하지 않았다.
이번 provider 검증은 in-process Create/전용 PostgreSQL에 연결한 범위이며 서비스 E2E나 운영 승인으로 확대하지 않는다.
