# CreateImportSession 접수와 원 receipt 복구

상태: **in-process Application·작은 Store·PostgreSQL·module 조립을 격리 구현**했다.
[ADR-084](https://github.com/refinvest-dev/context/blob/988ba63b9f0eecb8d9cdf83845964ea8d5d30029/docs/TRADING_REVIEW_IMPORT_CREATE_POLICY.md)의 Create 범위와
[착수/잔여 조건](../design/import-create-implementation.md)을 따른다. 실제 검사와 한계는 [검증 기록](../../engineering/IMPORT_CREATION_VERIFICATION.md)에 둔다.
HTTP route·Worker·실제 승인 registry/authority·migration·운영 인계는 연결하지 않았다. 후속 [32번](32-import-native-admission.md)에서 Native 준비/receipt·동일 Tx 출처 저장·실패 replay-only를 연결했다. 아래 초기 Selection/codec 설명보다 32번의 현재 Native 계약을 우선한다.

## 계층과 배치

| 위치 | 실제 책임 |
|---|---|
| [contract/importcreate](../../internal/modules/tradingrecord/contract/importcreate/create.go) | 문자열 ID의 Command·SessionID Result·안전한 내부 오류. API DTO가 아님 |
| [application/importing](../../internal/modules/tradingrecord/internal/application/importing/application.go) | 입력/권위·원 mapping 사전 조회·pin/ID 준비·최종 Tx·원 receipt 동등성 |
| [persistence Port](../../internal/modules/tradingrecord/internal/port/outbound/persistence/import_creation.go) | command용 Lookup/AcquireFence·parent/receipt 로드·Insert/Complete·소비자 Tx 함수 |
| [importpins Port](../../internal/modules/tradingrecord/internal/port/outbound/importpins/pins.go) | immutable 정책·typed Versions·원 metadata JSON을 반환하는 작은 Selection/Select |
| [pin codec](../../internal/modules/tradingrecord/internal/adapter/outbound/importpins/codec.go) | 승인/저장 metadata 구조를 읽어 typed 값으로 변환, JSON 원문 보존 |
| [PostgreSQL Store](../../internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing/store.go) | 기존 관계의 실제 SQL·Tx-bound Scope·현재 parent Guard·bounded receipt |
| [공개 Import 진입점](../../internal/modules/tradingrecord/importing.go)·[내부 조립](../../internal/modules/tradingrecord/internal/composition/importing.go) | 기존 Options/root profile 이름 유지·Runner/Scope binding·필수 callback·안전한 오류 변환. route/default 승인 없음 |

기능 안에서 파일은 실행 흐름·요청 동등성·replay, SQL은 fence/Insert·parent·receipt로 나눈다.
각 계층용 module.go나 CRUD 공통 부모를 추가하지 않는다. Aggregate/New/생성 Snapshot은 [29번](29-import-session-creation-model.md)의 책임이다.

## 호출과 Tx

```text
Command 값 복사/입력 검증 → 현재 authority (Tx 밖, 매 호출)
  → 사전 Tx: owner/operation/key mapping → Account/Book 잠금·현재 Guard
      mapping 있음 → 저장된 원 policy/pin의 bounded receipt → commit → 원 SessionID
      없음 → miss는 advisory, 신규 확정 아님
  → 승인 profile 선택·구조 검증 → ID 할당·clock (Tx 밖)
  → 최종 Tx: namespace fence → Account → Book → 기존 Session
      현재 owner/관계/ACTIVE/tombstone 확인 → 기존 승자면 원 receipt replay
      신규면 Domain.New → Insert → 저장 결과 확인 → Complete → commit → SessionID
```

사전 조회도 commit 실패면 Result를 반환하지 않는다. 최종 Tx의 경쟁에서 지면 준비한 current pin/ID로 승자를 덮어쓰지 않는다.
기존 mapping이 확인된 replay는 provider/ID를 호출하지 않는다. 소모된 미사용 ID는 재사용하지 않는다.
입력 pointer는 호출 초기에 복사하며 Tx callback은 동기 DB 작업만 한다. [ADR-0001](../adr/0001-transaction-bound-capabilities.md)에 따라
Application은 pool/Scope/pgx를 받지 않고 실제 소비자 Tx 함수와 Store만 받는다.

### fence의 물리 동작

기존 `trading_idempotency`의 owner+`createTradingImportSession`+key unique로 직렬화한다.
신규 최종 Tx는 64자리 0 fingerprint와 NULL resource의 **미commit 잠정 row**만 확보한다. 아직 payload 의미를 판정하거나 성공을 기록하지 않는다.
현재 parent Guard 뒤 신규 Session을 Insert하고 같은 Tx의 Complete가 원 fingerprint/resource를 한 번 연결한다.
Store는 자신이 얻은 신규 fence·owner/key·실제 Insert ID를 확인한다. 중간 실패/취소/known-abort는 Session/mapping 모두 rollback한다.
기존 committed NULL mapping·손상 pin·불일치 immutable binding은 Integrity이며 자동 복구/덮어쓰기하지 않는다.

같은 namespace의 다른 Book은 Guard 뒤 conflict다. 현재 검증한 순서는 mapping→Account→Book→Session이다.
공통 carrier를 새로 만들거나 lazy upsert하지 않았다. 전체 삭제/기존 scope-first writer와의 암묵 FK·unique·trigger 잠금 graph는 아직 검증하지 않았다.
실제 handover 전 모든 참여 writer의 순서와 삭제 우선권을 별도로 증명해야 한다.

## 승인 profile과 구조 검증

`ImportCreationOptions`의 NextID/Now/AuthorizeOwner/ResolvePins는 모두 필수이며 기본 구현이 없다.
ResolvePins는 신뢰된 조립 의존성이다. 실제 등록 승인·정책/버전 조합·정확 canonical hash/digest·신규 실행 지원을 일관되고 제한된 snapshot으로 반환해야 한다.
현재 callback seam만 구현했으며 registry/default provider와 실제 Compute 지원 증거는 없다. 사용자 JSON이나 exported DTO 자체를 승인 증거로 삼지 않는다.
기존 durable Snowflake allocator를 NextID로 연결할 수 있지만 production node registry/legacy seed·인계는 별도다.

codec은 raw JSON을 재직렬화하지 않는다. 중복/알 수 없는 key·대소문자 대체·잘못된 UTF-8/단독 surrogate·지원하지 않는 구조를 거절하고 Domain의 구조 검증을 적용한다.
이는 metadata codec이며 public request decoder/요청 예산 측정이 아니다. hash 문자열 형태 검사는 canonical hash 재계산이 아니고 digest 값의 보존은 content-address 검증이 아니다.
선택 Analytics nil·명시 empty terms map을 보존한다. policy 저장 column의 100자 제한은 Store에서 검사하며 공개 VersionIdentifier 200자 입력 제한과 구분한다.
신규 profile은 실제 지원하는 기존 저장 제약도 만족해야 한다. 원 replay는 오늘 registry/current/새 실행 가능성을 다시 요구하지 않는다.

승인 근거/manifest 공급과 legacy decode는 [ADR-0003](../adr/0003-manifest-backed-import-pins.md)·[상세 설계](../design/import-pin-provider.md)를 따른다.
공급 방식은 채택됐고 실제 provider/manifest·형식별 vector/legacy decoder는 아직 없다. 파일 checksum·현재 decoder 미지원만으로 내부 identity 승인/손상 판정을 대체하지 않는다.

## 원 receipt와 Guard

command의 Aggregate/receipt 로드는 Store다. 순수 상세 Query용 Reader를 만들지 않는다.
bounded receipt는 원 owner/Book·timezone/mode·정책/VersionSet와 현재 상태/삭제·metadata/version을 검증하며 전체 Session Restore가 아니다.
RECEIVED/VALIDATING/ACCEPTED/REJECTED/PROCESSING_FAILED 모두 원 ID replay를 허용한다. Run/Artifact/Revision을 만들거나 존재를 가정하지 않는다.
raw-only로 generation이 증가해도 전체 삭제로 판정하지 않으며, deletionPending/tombstone·비ACTIVE parent는 거절한다.
Account와 Book은 잠긴 저장 값을 각각 Restore하여 관계와 ACTIVE를 검사한다. metadata 조회용 Scope projection을 write Guard로 재사용하지 않는다.

fingerprint A는 BookID·source TZ·review TZ·mode·resolved/original policy·reference 순서다.
각 part의 UTF-8 byte 길이 ASCII decimal+NUL+원 bytes를 누적해 lowercase SHA-256을 만든다.
reference nil/empty는 같고 trim/NFC/case 교체는 없다. owner/operation은 namespace이며 새 ID/clock/전체 VersionSet JSON은 parts에 넣지 않는다.
reference는 Application에서 유효 UTF-8/100 scalar를 검증한다. HTTP의 malformed UTF-8/단독 surrogate 치환 전 거절은 future inbound의 별도 책임이다.

## 시각과 오류

Domain의 metadata instant는 UTC로 보존하고 Store가 명시 시각을 전달한다. pgx/PostgreSQL timestamptz 저장 결과는 microsecond precision으로 검증한다.
신규 row의 created/updated는 같아야 한다. 원 거래/hash timestamp를 truncate하거나 기존 데이터를 일괄 정규화하지 않는다.

내부 오류는 contract sentinel이다. 조립은 driver/provider 원문을 숨기고 취소/deadline·안전한 오류·commit UNKNOWN을 구분한다.
UNKNOWN이면 부분 SessionID를 반환하지 않는다. 같은 key의 fence/영속 receipt로 재조회하며 새 key/ID 재접수를 복구로 간주하지 않는다.
SELECT miss만으로 이전 Tx rollback을 확정하지 않는다. HTTP status/code/trace 변환과 실제 장애 중 ingress 복구는 아직 없다.

## Native 소비자 계약 후속

[확정 계약](../design/import-pin-consumer-contract.md)은 PinnedValues/PreparedSelection·원 receipt를 분리하고, Insert/Complete의 출처 binding과 준비 실패 후 replay-only fence 확인·miss rollback/오류 우선순위를 정의한다. 위 본문은 초기 Selection/Store 구현의 설명이다. 후속 [32번](32-import-native-admission.md)에서 기존 소비자를 Native 준비 값/원 receipt로 연결했다. 후속 [31번 값/Native binding](31-import-pin-values.md)은 격리 구현했으며 [IPC별 실제 검증 범위](../../engineering/IMPORT_PIN_VALUES_VERIFICATION.md#ipc-a별-범위)를 따른다. 실제 격리 연결/잔여 IPC는 [후속 검증](../../engineering/IMPORT_NATIVE_ADMISSION_VERIFICATION.md)을 따른다.

## 검증 한계와 다음 단위

[실제 PostgreSQL 검사](../../engineering/IMPORT_CREATION_VERIFICATION.md)는 동시 same key·다른 Book conflict·parent lock 대기·rollback·원 receipt replay를 검증한다.
synthetic pin/authority와 일부 기존 관계를 재현한 test-only schema를 사용한다. 기존 전체 migration·Run 관계·전체 writer·운영 DB 수용이 아니다.
다음 기능은 실제 승인 provider/legacy metadata의 호환성 확인 또는 Session 조회/후속 실행 중 별도로 선택한다.
Get/List·Upload·Validate/Retry·Dispatch/Publication/ACK·HTTP/Core consumer를 이 구현의 연장으로 자동 활성화하지 않는다.
