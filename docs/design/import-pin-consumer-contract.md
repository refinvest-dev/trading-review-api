# Import pin 소비자 계약 — 준비·저장·원 receipt

상태: **Go 내부 구현 정책 확정(2026-11-22), 1번 값/순수 binding 및 2번 Native Create/Store 격리 연결 구현**. [실제 source/검증 범위](../architecture/31-import-pin-values.md)와 [32번 연결/검증](../architecture/32-import-native-admission.md)을 따른다. 실제 승인 provider/운영은 미연결이다. 사용자 재검토/확정 요청에 따라 신규 준비와 원 receipt의 분리,
동일 Tx 저장·준비 실패 뒤 replay-only 확인을 확정했다. [검토 기록](../../engineering/IMPORT_PIN_CONSUMER_POLICY_REVIEW.md)은 현재 코드와 검증 공백을 구분한다.
제품 정책은 [ADR-084 Create](https://github.com/refinvest-dev/context/blob/61f29035bbb1547af0be4a6d98a1f99f600d4828/docs/TRADING_REVIEW_IMPORT_CREATE_POLICY.md)와
[ADR-085/Versioning §2.2](https://github.com/refinvest-dev/context/blob/61f29035bbb1547af0be4a6d98a1f99f600d4828/docs/TRADING_VERSIONING.md#22-신규-import-normalization-pin-hash-규칙)가 정본이다.
기존 [논리 저장](import-pin-provenance-storage.md)·[물리/Tx](import-pin-physical-storage.md)·[공급 V1](import-pin-supply-contract.md)·[release 신뢰](import-pin-release-verification.md)를 구체화한다.
공개 request/response·A fingerprint·namespace·hash projection·retention을 변경하지 않는다.

## 확정 결정

| ID | 결정 | 보장 |
|---|---|---|
| IPC-P01 | 신규 준비와 원 receipt의 값을 분리 | replay가 현재 승인/전체 archive 공급을 요구하지 않음 |
| IPC-P02 | 하나의 검증한 snapshot에서 prepared 생성 | pin·manifest/profile·evidence·terms가 서로 다른 공급 시점에서 섞이지 않음 |
| IPC-P03 | 기존 command Store의 Insert/Complete로 원자 저장 | Application이 artifact/Origin Repository를 따로 조율하지 않음 |
| IPC-P04 | 신규 준비 실패 뒤 예산 내 replay-only fence 확인 1회 | 원 승자는 복구하고, miss는 rollback하며 신규 접수/자동 retry를 수행하지 않음 |
| IPC-P05 | Native와 입증된 Legacy를 명시 판별 | nil/날짜/현재 codec 성공을 legacy proof로 해석하지 않음 |
| IPC-P06 | 불확실성·cleanup·현재 Guard·저장 오류를 보존 | 내부 miss가 실제 장애를 덮지 않고 provider 오류로 원 결과를 교체하지 않음 |
| IPC-P07 | 내부 계약/값·조립 경계를 유지 | Domain·공개 DTO에 archive/pgx·승인 I/O를 전파하지 않음 |
| IPC-P08 | Native부터 단계적으로 격리 연결 | 실제 공급/legacy/운영 수용을 타입 정의나 CI 성공으로 대체하지 않음 |

## 값과 소유권

아래 기본 이름/책임을 따른 값과 순수 binding은 [31번](../architecture/31-import-pin-values.md)에 구현했다. 후속 [32번](../architecture/32-import-native-admission.md)에서 Create/receipt 소비자를 연결했다. Selection은 구조 codec용으로 남고 실제 준비는 Prepare/PreparedSelection이다.
후속 Store/조립 인자 형태는 실제 소비자 변경에서 정하며, 역할을 합치거나 invariant를 느슨하게 바꾸지 않는다.

| 값 | 내용·소유권 | 포함하지 않는 것 |
|---|---|---|
| PinnedValues | Policy·typed Versions·원 VersionsJSON. 준비/receipt가 사용하는 내부 값 | 지원 승인 여부·current/default 선택·archive payload |
| NativeOrigin | hash rule·manifest SHA/profile ID·evidence SHA·terms snapshot ID/SHA. Session 종속 불변 출처 | 별도 Aggregate/Snowflake·새 owner 권위·공개 hash 입력 |
| PreparedSelection | PinnedValues·NativeOrigin·그 참조에 대응하는 bounded ArchiveInputs. 신규 접수 전용 | legacy 승인·현재 DB에서 default 재선택·열린 file/reader/SDK handle |
| ArchiveInputs | 검증한 manifest/evidence/terms 원 bytes·digest/크기. 역할별 정확 참조와 기존 예산 적용 | raw 거래·Compute 대형 산출물·credential·owner 데이터의 공유 보관 |
| ImportCreationReceipt | 기존 Session/parent/owner/상태·PinnedValues·원 provenance 판별. 작은 command 저장/복구 값 | PreparedSelection 전체·전체 terms·과거 binary·HTTP response DTO |

```text
신규: PreparedSelection = PinnedValues + NativeOrigin + ArchiveInputs
원 읽기: ImportCreationReceipt = 접수/현재 상태 + PinnedValues + 원 Provenance
Domain Session: 업무 필드 + Policy/Versions
공개 Create Result: 기존 SessionID
```

공통 PinnedValues는 승인 증거가 아니다. 신규 Native hash 검증과 과거 읽기 profile의 해석을 구분하고,
공통 타입을 만들었다는 이유로 신규 strict validator를 모든 과거 JSON에 적용하지 않는다. 원 JSON bytes를 재직렬화/정규화하지 않는다.
Domain은 자체 업무 필드를 유지한다. 이 값들을 Domain의 backing Snapshot으로 embedding하거나 file/승인 repository를 의존시키지 않는다.

PreparedSelection은 신뢰된 조립이 연결한 provider가 만든다. exported struct·private field·constructor·Approved bool 자체를 신뢰 증거로 쓰지 않는다.
provider는 구조/예산·raw digest·pin identity·정책/참조 binding·release/evidence·실제 terms/지원 조합을 해당 계약대로 검증해야 한다.
승인 artifact가 없으면 합성 vector/fixture를 production 승인으로 대신하지 않는다.

map/slice/bytes는 외부 입력을 받을 때 필요한 깊이로 복사하거나 소유권을 확보하고, mutable 참조를 외부에 노출하지 않는다.
읽기 전용 snapshot을 공유하더라도 반환 projection/복사 규칙을 명시해 caller 변경과 섞이지 않게 한다.
receipt마다 전체 catalog/artifact를 복제하지 않는다. 크기/개수/depth/aggregate 예산은 기존 공급 계약을 사용하며 새 숫자를 임의로 추가하지 않는다.

## 신규 준비와 저장 흐름

```text
입력 검증·현재 authority 확인
  → 사전 Tx: 원 namespace 조회 → 현재 Guard → known이면 원 receipt/commit
  → miss는 advisory
  → Tx 밖: 하나의 prepared snapshot 확보/검증 → durable ID 준비
  → 최종 Tx: namespace fence → Account → Book → 필요 시 기존 Session
      → 현재 Guard → 원 binding 비교
      → 승자 있음: 준비한 후보 대신 원 receipt
      → 신규: Domain.New → Insert(Session, prepared) → 저장 receipt 대조 → Complete
  → 지연 FK까지 COMMIT 성공 뒤 Result
```

Store의 목표 계약은 다음 성질을 갖는다. 아래 표는 계약이며 실제 Native source/SQL의 격리 검증 범위는 [후속 기록](../../engineering/IMPORT_NATIVE_ADMISSION_VERIFICATION.md)을 따른다. 운영 DDL의 실행 증거는 아니다.

| 능력 | 확정 보장 |
|---|---|
| Lookup/AcquireFence | 기존 owner+operation+key를 사용. 최종 namespace 직렬화 뒤 현재 Guard/원 의미 비교 |
| Insert | Session과 prepared의 Policy/Versions/raw JSON·Origin binding 일치 확인. 필요한 archive를 digest 순 확보·기존 row bytes 대조 후 native Session/Origin을 같은 Tx에 저장 |
| Insert의 반환 | 실제 저장 row와 출처에서 bounded receipt 반환. 아직 commit 전 값이며 외부 Result로 선반환하지 않음 |
| LoadCreationReceiptByID | 현재 접근 Guard 뒤 원 provenance/read profile로 읽기. current provider·새 후보/ID·actual terms 전체/과거 binary 없이 필요한 역사 metadata/binding만 검증 |
| Complete | 같은 capability/Tx에서 Insert한 owner/key/Session·원 pin/Origin binding만 완료. arbitrary ID·다른 출처·후발 준비로 mapping 교체 금지 |

Complete는 기존 인자를 유지해도 bound Store가 검증된 inserted binding을 보유/검증할 수 있으면 된다.
필요한 경우 작은 typed binding을 인자로 사용한다. 정확 signature는 구현 시 정하되 Session 존재만 확인하는 현재 EXISTS로 Origin/pin 보장을 대신하지 않는다.
같은 Tx에 참여하는 다른 Adapter도 이 규칙을 우회하지 않아야 하며 publication/삭제 전체 lock graph 수용은 별도다.

일반 Save/Update·범용 artifact Repository를 Application에 추가하지 않는다. archive SQL/FK·별도 row 모델은 PostgreSQL Adapter가 소유한다.
Domain 상태/신규 pin과 공급 출처가 서로 불일치하면 같은 Tx를 rollback하고 기존 committed shared archive/다른 owner binding은 보상 삭제하지 않는다.
외부 I/O·durable ID 할당은 Tx 밖이며, callback SQL을 goroutine으로 분리하거나 pool fallback/중첩 Tx를 추가하지 않는다.

## 준비 실패 뒤 replay-only 확인

신규 준비는 provider 선택/결과 검증과 그 뒤 ID 준비를 포함한다. 사전 miss 뒤 이 단계가 실패했더라도 그 사이 같은 key의 승자가 commit했을 수 있다.
원 결과 복구가 현재 provider·ID 공급의 정상 여부에 좌우되지 않도록 다음 한 번의 확인을 수행한다.

| 상황 | 처리 |
|---|---|
| 입력/권위 검증 실패 | 기존 오류로 종료. 준비/probe를 시작하지 않음 |
| request가 이미 취소/만료 | 요청 Context 오류 유지. Background로 교체해 probe/신규 작업을 시작하지 않음 |
| 준비 실패·유효한 요청 예산 존재 | 같은 요청 예산 안의 짧고 유한한 Tx로 replay-only fence 확인 1회. provider/ID 재호출 없음 |
| 원 fence에 기존 binding 있음 | 현재 Guard/원 fingerprint·receipt 검증. 준비 오류 대신 원 결과 또는 그 binding의 conflict/정합성/접근 오류 반환 |
| fence를 확보했으나 원 binding 없음 | 내부 miss 신호로 Tx를 rollback. 잠정 request mapping도 남기지 않음. clean rollback이면 기존 준비 오류를 안전하게 반환 |
| fence 대기 timeout/취소 | 부재/새 접수로 해석하지 않음. 해당 Context/DB 오류와 이미 존재하는 원 commit 불확실성을 보존 |
| probe 자체 commit 결과 불명확 | 기존 OutcomeUnknown으로 zero Result. 원 key/fence 복구 대상으로 남김 |
| rollback cleanup 실패 | miss/준비 오류로 덮지 않고 기존 cleanup/Unavailable 경계로 처리. 자동 retry 없음 |

이 경로는 replay만 수행한다. 신규 Session·Origin/archive·Complete·새 public key·추가 ID를 만들지 않는다.
AcquireFence가 잠정 row를 넣었다면 miss 때 callback을 성공으로 끝내 commit해서는 안 된다.
callback의 내부 miss와 Runner 결과를 함께 판단하며 cleanup 실패가 섞인 miss를 “정상 미발견”으로 풀지 않는다.
원 key/fence 보관·삭제 control이 없는 실제 namespace에 이 부재 판정을 임의 적용하지 않는다.

확인 1회는 provider 재시도나 일반 DB retry 정책이 아니다. 예산 숫자를 여기서 정하지 않으며 구현에서는 남은 request budget 안에 유한 상한을 둔다.
이미 UNKNOWN인 원 작업의 복구는 별도 유효 recovery Context와 원 identity를 사용하는 [ADR-0001](../adr/0001-transaction-bound-capabilities.md)을 따른다.
새 준비 실패만으로 원 COMMIT UNKNOWN을 만들거나, 기존 UNKNOWN을 준비 오류/SELECT miss로 해소하지 않는다.

## 내부 miss와 오류 번역

replay-only miss는 Application과 Tx 조립 사이의 내부 control outcome이다. public `contract/importcreate`/OpenAPI에 새 오류 code를 추가하지 않는다.
내부 sentinel 또는 typed control outcome을 사용할 수 있지만, 조립이 모든 비공개 신호를 먼저 Unavailable로 바꿔 의미를 잃게 해서는 안 된다.
반대로 miss를 먼저 찾고 반환해 ErrRollbackCleanup·취소·실제 OutcomeUnknown을 숨겨서도 안 된다.

| 우선 분류 | 규칙 |
|---|---|
| 실제 commit UNKNOWN | 원인과 불확실성 유지, 부분 Result 없음. 일반 provider 실패와 구분 |
| rollback cleanup 실패 | 내부 원인/observer 보존, 안전한 기존 오류로 번역. miss/준비 오류 fallback 금지 |
| 실패한 확인의 취소/deadline | 기존 Context 의미 보존. 무단 Context 연장/새 접수 없음 |
| 현재 Guard/원 저장 의미 오류 | 현재 권위/접근·원 fingerprint conflict·저장 정합성 오류를 준비 오류보다 우선. 외부에 민감한 원문 미노출 |
| clean rollback으로 확인된 내부 miss | 원 provider/ID 준비 오류를 기존 안전한 오류 registry로 반환. miss 자체를 public 반환하지 않음 |

32번 구현은 Tx 내부의 importCreationTxError에서 exact clean miss만 보존하고, 최외곽 importCreationError는 공개 안전 오류로 번역한다. joined cleanup/UNKNOWN·취소는 우선 처리한다.
오류 원문·manifest 내용·SQL/driver/provider 메시지는 public Result/오류에 포함하지 않고, 내부 관측도 payload/key/credential 없이 분류된 metadata만 기록한다.

## Native와 Legacy 읽기

신규 PreparedSelection은 Native 전용이다. read provenance는 명시 판별을 사용하고 Native/Legacy 두 의미를 섞지 않는다.
Native는 정확 Origin이 필수이며, Legacy는 실제 입증한 producer/read profile와 원 Session/binding의 proof가 필수다.
둘 다 있거나 둘 다 없는 상태·알 수 없는 read profile은 안전하게 중단한다. nil/날짜/현재 decoder 통과를 legacy proof로 대체하지 않는다.

첫 구현은 Native부터 연결한다. 실제 inventory/consumer 없이 LegacyReadProof struct·decoder·DB proof row를 선제 생성하지 않는다.
기존 source/fixture를 신규 Native로 자동 표시하거나 stored JSON/hash/ID·mapping을 backfill하지 않는다.
기존 codec/legacy reader를 일괄 교체하지 않고, 신규 Native 검증 경로와 입증된 과거 해석을 명시적으로 분리한다.
retired profile의 정상 원 receipt와 새 실행 지원/actual terms 부재를 구분한다. raw-only는 원 출처를 보존하고 full 삭제/현재 Guard는 replay에도 우선한다.

## Go 배치와 조립

기존 importpins Port(현재 `tradingrecord/importing/internal/port/importpins`)에 준비/읽기 공통의 필요한 값·provider 함수 계약을 두고,
`persistence`의 command Store/receipt가 실제 소비하는 값을 참조하는 방향에서 시작한다. 새 platform 공통 모델/Port 복제·타입별 하위 package는 만들지 않는다.
Domain은 이 outbound 값/승인 파일을 import하지 않으며 pgx/Scope는 Adapter/조립에 남는다.
함수 주입과 작은 소비자 계약을 유지한다. 모든 Use Case interface·계층별 module.go·범용 상속/DI container는 도입하지 않는다.

root 공개 조립은 [ADR-0004](../adr/0004-explicit-module-composition.md)의 작은 API를 유지한다.
`Selection`·`ImportPinProfile`·`ResolvePins` 변경은 실제 조립/테스트 소비자를 함께 확인하고 root 밖으로 중첩 internal 타입을 노출하지 않는다.
생성/목록마다 wiring을 늘리지 않는다. 실험 package의 API를 production 코드에서 import하지 않으며, 검증한 identity/codec은 필요할 때 실제 module 소비 위치로 이관한다.
고정 vector의 기대값을 Go 구현으로 재생성하지 않는다.

## 구현과 수용 순서

| 순서 | 명시할 구현 범위 | 종료 조건 |
|---|---|---|
| 1 | 필요한 값·순수 생성/복사/binding 검증. 기존 입출력/조립 변경 계획과 연결 | Native 준비와 읽기 값 분리·원 JSON/identity·aliasing/예산·미지원 구분 검사. 실제 승인 profile로 표시하지 않음 |
| 2 | 기존 Create Application/command Store/receipt/Complete·내부 miss 번역의 Native 격리 연결 | 실제 PostgreSQL에서 같은 Tx/지연 commit·replay·준비 실패 경합/rollback·원 binding/현재 Guard 수용 |
| 3 | 실제 신뢰된 provider·release/terms·필요한 입증 legacy와 환경 연결 | 실제 artifact/build/report/Compute exact·형식별 reader·환경별 장애 증거 |
| 4 | 확정 target DB·HTTP/운영 인계 | migration authority/history·최소 권한·전체 writer/삭제 control·backup restore·단일 TR writer 인계·consumer 수용 |

1번의 값/순수 binding은 [격리 검증](../../engineering/IMPORT_PIN_VALUES_VERIFICATION.md)을 수행했다. 2번의 실제 Create/Store/receipt·조립/오류 경계도 [격리 검증](../../engineering/IMPORT_NATIVE_ADMISSION_VERIFICATION.md)했다. 다음은 3번의 실제 공급/provider 범위를 정하는 것이다. 전체 공급/legacy/운영 수용까지 완료한 것은 아니다.
contract/constructor의 형식 선택은 구현에서 정할 수 있지만 타입 역할·동일 Tx·오류/replay 보장은 구현 편의로 바꾸지 않는다.

아래 IPC-A는 **전체 소비자 수용 계획**이다. [현재 Native 연결의 IPC별 상태](../../engineering/IMPORT_NATIVE_ADMISSION_VERIFICATION.md#ipc-수용-범위와-남은-조건)와 초기 [값 검증 기록](../../engineering/IMPORT_PIN_VALUES_VERIFICATION.md#ipc-a별-범위)에서 부분 검증/미실행을 구분한다. 기존 [identity](../../engineering/IMPORT_PIN_IDENTITY_VERIFICATION.md)·
[Origin SQL](../../engineering/IMPORT_PIN_ORIGIN_SQL_VERIFICATION.md)·[UNKNOWN 실험](../../engineering/IMPORT_PIN_UNKNOWN_RECOVERY_VERIFICATION.md)의 성공을 이 연결의 완료로 집계하지 않는다.

| ID | 구현 후 확인할 성질 |
|---|---|
| IPC-A01 | 공통 pin/준비/receipt 역할 분리·원 JSON 보존·외부 map/slice/bytes 변경 격리 |
| IPC-A02 | 단일 snapshot의 pin/profile/evidence/terms binding·기존 예산/identity 불일치 거절 |
| IPC-A03 | Domain/Port/Adapter/조립 import 경계·production에서 experiment import 없음 |
| IPC-A04 | 실제 Create 경로의 Session/Origin/archive/Complete 전체 rollback·commit 실패 시 zero Result |
| IPC-A05 | Session과 prepared의 policy/typed pin/원 JSON/출처 불일치 거절 |
| IPC-A06 | Complete의 다른 owner/key/Session/원 pin·Origin 교체/재사용 거절 |
| IPC-A07 | known replay·최종 승자 모두 current provider/신규 후보·ID 없이 원 receipt 유지 |
| IPC-A08 | preflight miss 뒤 provider/검증/ID 준비 실패와 타 요청 commit 경합에서 원 fence로 승자 복구 |
| IPC-A09 | 준비 실패 후 fenced miss는 원 준비 오류·Session/Origin/archive/잠정 mapping 0건, provider/ID 재호출 없음 |
| IPC-A10 | fence 대기 deadline/취소·원 UNKNOWN을 부재/새 접수로 바꾸지 않음 |
| IPC-A11 | 내부 miss가 조립을 통과하되 cleanup/취소/UNKNOWN 우선·원 오류/안전한 메시지 경계 보존 |
| IPC-A12 | Native/입증 Legacy/미지원/손상 구분·native validator의 과거 일괄 적용·자동 backfill 없음 |
| IPC-A13 | 현재 Guard/foreign scope/차단·raw-only 원 receipt 유지의 실제 Create 연결 회귀 |
| IPC-A14 | 공개 Result·A fingerprint/원 namespace/hash projection·기존 wire 불변 |
