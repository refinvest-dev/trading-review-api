# Native Import pin의 Create·Store·원 receipt 연결

상태: [소비자 계약](../design/import-pin-consumer-contract.md)의 **2번 Native in-process 연결을 격리 구현**했다.
[31번 값/순수 binding](31-import-pin-values.md)을 기존 [30번 접수 흐름](30-import-creation-admission.md)에 연결했다.
[실제 검증·잔여 IPC](../../engineering/IMPORT_NATIVE_ADMISSION_VERIFICATION.md)를 따른다. 실제 승인 provider·설치 migration·legacy reader·HTTP는 별도다.

## 작은 값과 실제 소비자

| 위치 | 책임 |
|---|---|
| [Application](../../internal/modules/tradingrecord/internal/application/importing/application.go) | Prepare로 하나의 PreparedSelection 확보. 입력/권위·현재 Guard·원 fingerprint 의미 유지 |
| [recovery.go](../../internal/modules/tradingrecord/internal/application/importing/recovery.go) | 준비 실패 뒤 한 번의 bounded replay-only Tx. clean miss rollback 후 원 준비 오류 |
| [Store Port](../../internal/modules/tradingrecord/internal/port/outbound/persistence/import_creation.go) | Insert에 PreparedSelection, receipt에는 PinnedValues/NativeOrigin. 실행용 archive를 receipt에 싣지 않음 |
| [PostgreSQL Store](../../internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing/store.go) | Session·native marker·Origin·archive·mapping을 동일 Scope/Tx로 저장. Complete의 원 binding 재검증 |
| [origins.go](../../internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing/origins.go) | digest 순 archive adoption·원 bytes 대조·Origin insert·inserted binding 비교 |
| [receipt.go](../../internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing/receipt.go) | 현재 Session 접근 검사·native marker/Origin·bounded 역사 metadata 조회 |
| [DecodeNativeReceipt](../../internal/modules/tradingrecord/internal/adapter/outbound/importpins/receipt.go) | 원 pin hash·metadata SHA·선택 profile/evidence 참조 검증. actual terms payload/현재 provider 없이 읽기 |
| [공개 조립](../../internal/modules/tradingrecord/importing.go) | 기존 Native profile/Origin·Options·생성 함수 이름과 필수 probe budget을 유지하는 얇은 진입점 |
| [내부 조립](../../internal/modules/tradingrecord/internal/composition/importing.go) | 실제 Store/Application·Prepare·Tx-bound scope와 내부 miss/오류 번역 |

새 계층별 module.go·interface·타입별 directory를 만들지 않았다. Domain Session의 자체 업무 필드/New/Snapshot을 유지하며,
Domain은 공급 파일·outbound 준비 값·pgx를 import하지 않는다. Application은 작은 함수와 Store만 받는다.

## 준비·저장·완료

```text
입력·현재 authority → 사전 Tx: 원 key 조회·현재 parent Guard
  known: 원 Native receipt → COMMIT → 원 SessionID
  miss: advisory
Tx 밖: trusted ResolvePins → BindNative → PreparedSelection → durable ID
최종 Tx: namespace fence → Account → Book → 현재 Guard
  승자 있음: 원 binding/receipt, 후보는 사용하지 않음
  신규: Domain.New → Store.Insert(session, prepared)
    → Policy/typed pin/원 bytes·Native binding 대조
    → digest 순 archive 확보/기존 bytes 대조
    → Session(native marker)·Origin 저장 → 저장 receipt 대조
    → Complete: 현재 parent/저장 receipt/원 inserted binding 재검증
    → 원 key에 fingerprint/resource 단일 연결
COMMIT(지연 FK 포함) 성공 → Result
```

archive INSERT의 conflict는 기존 row를 덮지 않는다. 같은 digest의 실제 bytes/byte_count가 다르면 Integrity로 전체 rollback한다.
DO NOTHING 뒤 lock 전에 collector가 row를 지운 경우 이 Tx를 Unavailable로 중단한다. 개별 SQL 자동 retry/다른 자료로 대체하지 않는다.
실패한 새 binding을 정리한다는 이유로 다른 committed Session이 참조하는 archive를 보상 삭제하지 않는다.

Complete는 같은 Store가 Insert한 owner/key/Session과 보유한 원 receipt만 완료한다. 현재 parent를 다시 검사하고 저장 row를 다시 읽는다.
입력·원 pin JSON·Origin·상태/시각/version이 바뀌었으면 완료하지 않는다. UPDATE는 원 namespace·pending mapping·정확 Origin을 조건으로 확인한다.
일반 Save/Update로 이 절차를 우회하지 않는다. 전체 writer/삭제/GC 잠금 graph와 최소 권한은 운영 연결 전 별도 수용이다.

## 실행 준비와 원 receipt 분리

신규 저장은 manifest/evidence/**actual terms** 세 artifact의 원 bytes와 SHA를 고정한다.
원 receipt는 Session의 pin과 Origin·manifest/evidence만 읽는다. terms ID/SHA와 원 pin map의 연결은 metadata에서 확인하며,
terms payload·현재 provider/승인 registry·과거 Compute executable을 읽거나 요구하지 않는다. 실행 지원 확인을 원 접수 결과 복구에 다시 부과하지 않는다.

pin JSON·manifest·evidence는 SQL에서 byte 상한을 넘으면 payload 대신 NULL을 반환해 실패하도록 한다.
필수 metadata 부재/손상은 Integrity, 명시 저장 hash rule 미지원은 Unavailable이다. NULL marker/Origin 부재를 legacy proof로 추측하거나 repin하지 않는다.
이 Native 전용 Store를 과거 미입증 행에 설치하는 것은 지원되지 않는다. 실제 legacy 판별/proof/decoder는 별도다.

## 준비 실패와 내부 control

provider/결과 binding/ID 준비 실패 뒤 요청 Context가 살아 있으면 원 namespace fence를 **한 번** 더 확인한다.
`ReplayProbeTimeout`은 조립의 필수 양수 값이며 `context.WithTimeout(requestCtx, budget)`으로 남은 요청 예산을 넘지 않는다.
숫자를 숨긴 기본값이나 Background 재시도는 없다. App 생성자에도 같은 예산을 전달한다.

| 결과 | 처리 |
|---|---|
| 원 승자 존재 | 현재 Guard·원 fingerprint·원 receipt를 확인해 원 결과 또는 현재 접근/정합성 오류 |
| 잠정 fence만 확보/원 결과 없음 | 정확 내부 ErrNoCreationReceipt로 callback 실패 → 잠정 mapping 포함 rollback → clean miss이면 원 준비 오류 |
| 대기 timeout/취소 | 부재/신규 접수로 바꾸지 않고 Context/DB 실패. 신규 Insert/Complete·provider/ID 재호출 없음 |
| 실제 admission/probe COMMIT UNKNOWN | OutcomeUnknown·zero Result. 원 key의 별도 복구 대상으로 유지 |
| rollback cleanup 실패 | miss fallback보다 우선, 기존 observer/안전한 Unavailable 경계 |

Tx 조립은 **정확히 일치하는 clean miss만** 내부로 전달한다. `errors.Is`로 joined miss를 먼저 풀면 cleanup/UNKNOWN을 숨길 수 있다.
최외곽 공개 함수는 내부 sentinel·driver/provider 원문을 반환하지 않는다. 현재 Guard/conflict/receipt 오류는 준비 실패보다 우선한다.
ID allocator/provider/authority 등 준비 의존성의 불확실성은 Import 접수 Tx의 UNKNOWN이 아니므로 Unavailable로 분류한다.

## 조립 호환성과 설치 경계

`ImportCreationOptions.ResolvePins`는 기존 profile 필드 외에 Origin과 manifest/evidence/terms 원문을 제공해야 한다.
`ReplayProbeTimeout`도 필수다. module root는 중첩 internal 값을 노출하지 않는다. 공유 primitive profile/Origin은 public importcreate contract에 두고 root 이름은 alias로 보존한다. 이는 HTTP DTO나 승인 증거가 아니다.
in-process 조립 소비자는 새 자료/예산을 명시해야 하며
기존 구조 예시만 주거나 NULL Origin으로 기본 승인하지 않는다. public Command/Result·A fingerprint·namespace·HTTP schema는 바꾸지 않았다.

BindNative는 selected binding factory다. 전체 공급 Schema·미선택 profile·외부 expected SHA·release/build/report·actual Compute 지원 승인을 대신하지 않는다.
실제 provider는 [공급 계약](../design/import-pin-supply-contract.md)·[신뢰 검증](../design/import-pin-release-verification.md)을 먼저 만족해야 한다.
조립 함수/SQL이 존재해도 route/실제 provider를 자동 활성화하지 않는다.

새 relation/marker/FK는 [고유 test schema](../../internal/modules/tradingrecord/tests/integration/importcreate/schema_test.go)로만 설치/검증했다.
실제 target DB migration·기존 history/legacy·권위/ID 운영·Core writer 중단 인계·backup restore·HTTP/Worker·전체 삭제/GC 수용은 남아 있다.
다음은 실제 공급 provider의 전체 Schema/trust 검증을 구현할 범위를 정하고 필요한 release 근거를 확보하는 단계다.
