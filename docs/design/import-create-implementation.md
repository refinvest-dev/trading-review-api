# CreateImportSession 격리 구현 착수 범위

검토일: 2026-11-17. Go 기준 `5a398b9a1293fb6c90190f4cbb15005924c956e6`, Context `05113497520c9425d9ec9f130d5902797adefac1`, Core `f7fe434a8d65d0d826d9750da0272cb04f8189a5`.
**상태: [ADR-084 Create 정책](https://github.com/refinvest-dev/context/blob/45473fb6f180cb2374e4b60ff1b2f9734edf8fab/docs/TRADING_REVIEW_IMPORT_CREATE_POLICY.md)으로 Create 한정 정책은 채택됐다. [in-process Application/Store·조립](../architecture/30-import-creation-admission.md)까지 격리 구현했다. 실제 승인 registry/authority·HTTP/운영 수용은 별도다.**
[정책 연결·재검토](../../engineering/IMPORT_CREATION_POLICY_REVIEW.md)에서 실제 검사/미실행을 확인한다.
[Import 전체 설계](importing-usecases/README.md)의 첫 Create만 대상으로 한다.
[현재 구현 현황](../../engineering/IMPLEMENTATION_STATUS.md)과 [이번 조사 기록](../../engineering/IMPORT_CREATION_SCOPE_REVIEW.md)을 함께 읽는다.

승인 provider 후속의 공급/legacy 읽기 규칙은 [채택한 ADR-0003](../adr/0003-manifest-backed-import-pins.md)·[상세 설계/구현 전 gate](import-pin-provider.md)에서 확인한다. 실제 provider/manifest·legacy 수용이 완료된 것은 아니다.

## 선택한 다음 단위

Account/Book 생성·단건/목록 이후, 현재 Book 아래 **빈 RECEIVED ImportSession과 원 command mapping을 같은 Tx로 만드는 능력**을 첫 구현 단위로 삼았다. pin/replay·길이·접근과 Tx 보장은 ADR-084로 확정됐고 [신규 RECEIVED Domain](../architecture/29-import-session-creation-model.md)·[단위/기존 회귀](../../engineering/IMPORT_SESSION_DOMAIN_VERIFICATION.md)를 구현·검증했다. [Application/Store·pin codec·조립과 PostgreSQL 검증](../../engineering/IMPORT_CREATION_VERIFICATION.md)을 후속 구현했다. 실제 승인 provider/HTTP는 아직 없다.
작은 수직 단위로 Domain → Application/작은 Store → PostgreSQL/조립 → 격리 수용을 연결한다.
모든 Domain이나 모든 Repository를 먼저 구현하는 순서를 택하지 않는다.

| 포함할 후보 | 이번 단위에서 제외 |
|---|---|
| 새 Session의 typed ID·소유 Book/owner·선언 입력·정책/버전 pin·생성 불변식 | Artifact 업로드·Object/암호화·CSV/정규화 계산 |
| Create Command/SessionID Result·현재 authority 주입·Account/Book write Guard | Validate/Retry·Run/Dispatch·Worker·Publication·ACK |
| request namespace fence·현재 Guard·Insert/Complete 원자성·known replay | Session 상세 Get/List·quality response·full HTTP 응답 조립 |
| 명시 ID/시각·Tx 밖 pin 준비·Tx 안 최종 검증·동시성/rollback 계획 | 실제 Member/issuer·Core relay·route·migration/운영 DB 인계 |

새 Session은 artifact 0개, Run/Dispatch/Revision 없음, status=RECEIVED, version/generation=0, deletionPending=false다.
Book.latest pointer나 기존 Session·Run을 갱신하지 않는다. 파일 두 개가 모여도 명시 Validate 전에는 계산하지 않는다.
V3의 `trading_normalization_active_session_uq`는 **한 Session의 active NormalizationRun 제약**이다.
이름만 보고 Book당 RECEIVED Session 하나라는 unique나 접수 제한을 추가하지 않는다.

## 현재 source와 정본의 차이

| 근거 | 실제 관측 | 적용 판단 |
|---|---|---|
| [Core Create](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/create/CreateTradingImportSessionService.kt) | Account→Book lock/ACTIVE 확인 뒤 claim, POLICY는 고정 V1, currentJson은 신규 분기에서만 저장 | 기존 사실. Go의 전체 writer/carrier 준비·pin/replay 후보를 이미 구현했다고 보지 않음 |
| [Core Session](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/TradingImportSession.kt) | create는 RECEIVED/빈 artifact; raw-only는 generation 증가와 deletionPending을 구분 | 생성과 실행/삭제 상태를 분리. generation>0만으로 전체 삭제라 판정하지 않음 |
| [API §5.1](https://github.com/refinvest-dev/context/blob/05113497520c9425d9ec9f130d5902797adefac1/docs/TRADING_REVIEW_API.md#51-import-requeststatus) | optional policy는 admission에서 immutable ID로 resolve하여 저장 | mutable latest 저장·기존 pin을 오늘 current로 교체 금지 |
| [현재 request schema](https://github.com/refinvest-dev/context/blob/05113497520c9425d9ec9f130d5902797adefac1/openapi/core-api.yaml) | 두 timezone·declaredPositionMode 필수, nullable policy/reference, reference maxLength=100 | API req/res와 C/Q/Result 분리. 별도 Create VersionSet 필드 추가 없음 |
| [IC-P02/03 후보](https://github.com/refinvest-dev/context/blob/05113497520c9425d9ec9f130d5902797adefac1/docs/TRADING_REVIEW_IMPORT_CONTRACT_DRAFT.md)·[replay 후보](https://github.com/refinvest-dev/context/blob/05113497520c9425d9ec9f130d5902797adefac1/docs/TRADING_REVIEW_IMPORT_REPLAY_DRAFT.md) | Create exact pin·Validate 확인·원 policy로 replay를 제안 | ADR-076 DRAFT 유지. 문서 merge/다른 Workflow 정책으로 자동 채택하지 않음 |
| [ADR-083](https://github.com/refinvest-dev/context/blob/05113497520c9425d9ec9f130d5902797adefac1/docs/TRADING_REVIEW_BOOK_METADATA_POLICY.md) | ARCHIVED parent/Book의 metadata Get/List만 허용 | metadata read Guard를 Import 생성/replay의 write Guard로 재사용하지 않음 |

후속 [ADR-084 Create 정책](https://github.com/refinvest-dev/context/blob/45473fb6f180cb2374e4b60ff1b2f9734edf8fab/docs/TRADING_REVIEW_IMPORT_CREATE_POLICY.md)이 Create의 좁은 범위를 확정했다. 위 source/기존 후보는 착수 당시 관측이며 IC-P02/03의 Create 부분에 정본이 우선한다. 새 VersionSet·profile·hash·error registry를 만들지 않고 Validate/Retry 등 나머지 ADR-076 후보는 유지한다.

## Command·Result와 Domain

아래 내부 Command/Result는 [실제 contract](../../internal/modules/tradingrecord/contract/importcreate/create.go)와 대응한다. HTTP body에 OwnerID를 허용하는 DTO가 아니다.

```go
type Command struct {
    OwnerID                string
    BookID                 string
    Key                    string
    SourceTimezone         string
    ReviewTimezone         string
    DeclaredPositionMode   string
    DataPolicyVersion      *string
    ClientRequestReference *string
}

type Result struct {
    SessionID string
}
```

검증된 경로만 OwnerID를 공급한다. 권위 callback은 필수이며 Tx 밖에서 매번 검증한다. 숫자 ID나 Member FK는 인증 증명이 아니다.
Domain에는 typed ID, 명시 시각·현재 부모의 검증된 값·승인된 pin을 전달한다. HTTP/SQL/JSON decoder·clock/registry I/O를 넣지 않는다.

- Session struct를 파일 상단에 두고 자체 private field를 선언한다. BaseAggregate·거대한 Snapshot embedding을 도입하지 않는다.
- New와 private validate는 신규 RECEIVED 불변식을 검사한다. ID·owner/Book·MVP mode·timezone·pin/정책·시각/동시성 값을 명시한다.
- Restore는 실제 저장 상태의 재조립이다. 신규 New의 기본값으로 손상/legacy 누락을 채우지 않는다.
- 기존 ACCEPTED/VALIDATING Session replay를 지원하려고 RECEIVED 전용 모델에 Run/Artifact/Revision을 없던 것으로 복원하지 않는다.
  첫 Create의 known replay는 필요한 owner/parent·생성 pin·현재 lifecycle와 mapping을 읽는 **bounded 전용 값**으로 구현했다.
  이를 전체 Aggregate 복원이나 Session 상세 Query 완료로 표시하지 않는다. 전체 Restore는 각 상태의 실제 필수 관계를 지원할 때 추가한다.
- Artifact·NormalizationRun의 빈 패키지/더미 interface·업무 전이는 선제 생성하지 않는다. optional/mutable 값은 경계에서 복사한다.

timezone은 Book의 reviewTimezone을 자동 상속하거나 같은 값으로 강제하지 않는다. 기존 고정 IANA catalog 사용 가능성을 검토하되,
새 Domain이 Book의 특정 helper에 무분별하게 결합되지 않도록 작은 의미 공유 여부와 Java/Go 허용 이름 차이를 확인한다.
host 파일에 의존하는 `time.LoadLocation` 성공만으로 저장 pin/정본 유효성을 판정하지 않는다.

권고 배치는 현재 모듈 안에서 얕게 시작한다. 아래는 구현 시 필요한 파일의 후보이며 빈 디렉터리를 생성한 것이 아니다.

```text
tradingrecord/
  contract/importcreate/command.go           # 실제 모듈 외부 caller용 C/Result·safe 오류
  importing.go                              # 공개 Options/생성 진입점
  internal/composition/importing.go          # Runner/ID/권위/pin 상세 연결
  internal/domain/importing/session.go       # Session·New·private validate, 필요한 복원 경계
  internal/application/importing/create.go   # 입력/Guard·원 pin/replay·신규 접수 흐름
  internal/port/outbound/persistence/import_creation.go
  internal/adapter/outbound/postgres/importing/create.go
  tests/integration/importcreate/            # 실제 Tx/멱등·부모 Guard 수용 시
```

단위 테스트는 대상 package 옆에 둔다. 기능이 커질 때 같은 package의 응집된 파일로 나누고 `create/service/impl`이나
계층마다 module.go를 추가하지 않는다. 외부 caller가 아직 필요 없다면 C/Result는 inbound port에 둘 수 있으며 같은 타입을 중복 선언하지 않는다.
module root는 조립만 하고 Domain/Application이 Module handle·기술 Scope를 받지 않는다.

## Store·Tx와 실행 순서 후보

[ADR-0001](../adr/0001-transaction-bound-capabilities.md)·[통합 IT-T01](importing-decisions.md#it-t01--공통-잠금-우선안-정합화)을 따른다.
현재 Account/Book creation Store의 형태는 참고이며 Import에 필요한 능력을 의미 없이 거대 Repository에 추가하지 않는다.

| 능력 후보 | 필요한 의미 |
|---|---|
| owner-filtered mapping 조회 | 최초 resource/policy binding과 New/Completed/Incomplete를 구분. NULL→0 금지 |
| AcquireFence | owner+`createTradingImportSession`+key 직렬화, business Tx 안의 잠정 상태. 아직 conflict/replay 확정 아님 |
| LoadParentByBookID | owner-filtered 부모 탐색 뒤 Account→Book의 현재 write Guard·관계 재검증 |
| CompareClaim | Guard 뒤 payload 비교. 같은 key/다른 Book은 같은 namespace 안의 conflict |
| LoadCreationReceiptByID | command replay용 값. 원 owner/Book·정책 pin과 현재 삭제 상태를 검증; 순수 상세 Query와 구분 |
| Insert·Complete | 새 RECEIVED row와 원 claim/resource 연결을 같은 실제 Tx로 저장 |

일반 Update/SaveAll/forUpdate bool은 필요하지 않다. Reader는 후속 순수 조회용이며 command replay용 로드는 Store 책임이다.
실제 메서드 서명·typed receipt/error·SQL은 [30번 구현 설명](../architecture/30-import-creation-admission.md)과 연결된 source에서 확인한다. public contract에 pgx/Scope/Domain을 노출하지 않는다.

```text
입력/현재 authority 검증
  → committed mapping 사전 확인(필요할 때; miss는 신규 확정이 아님)
  → 신규 후보의 ID·승인된 immutable pin 준비(Tx 밖)
  → 하나의 business Tx
      request namespace fence
      → 검증된 공통 carrier(도입한다면) → Account → Book → 기존 Session
      → 현재 owner/관계/삭제·operation Guard
      → 원 payload/binding 비교
      → known replay 또는 RECEIVED Insert + mapping Complete
  → commit 뒤 SessionID 반환
```

외부 registry/Compute/Storage 호출은 Tx 밖이다. 신규 후보를 준비한 뒤 경쟁에서 지면 승자 mapping/pin으로 replay하며 후보로 덮어쓰지 않는다.
ID 소모는 허용하지만 미사용 ID를 재사용하지 않는다. resolver의 현재 값과 원 receipt의 pin은 다른 값이다.
carrier의 실제 관계/legacy 설치·모든 writer 참여는 아직 기술/운영 조건이다. 기존 Account에 누락 carrier를 lazy upsert하거나
scope-first 경로와 무검토 혼용해 전체 삭제 정합성을 보장했다고 하지 않는다. 격리 fixture 성질과 전체 writer 증명을 구분한다.
Scope 누락/종료·foreign pool·중첩을 오류로 거절하며 callback 안 비동기 DB 작업은 없다.

## 채택한 정책과 남은 상세

| ID | 현재 결정 | 실제로 남은 조건 |
|---|---|---|
| CIS-G01 | 생성 immutable policy/exact VersionSet·원 policy/mapping으로 known replay 채택 | 원 legacy pin/binding과 승인 provider/profile·실제 경쟁/오류 수용 |
| CIS-G02 | owner+operation+key와 legacy A·reference null/empty·명시/원 resolved policy 동등성 보존 | byte oracle·원 receipt/NULL/손상 복구, 기존 mapping 덮어쓰기 없음 |
| CIS-G03 | 유효 Unicode scalar 최대 100·잘못된 UTF-8/단독 surrogate 거절·원문 보존 채택 | 실제 strict decoder·Core relay/Web·100/101/escape/combining/정상 U+FFFD 수용 |
| CIS-G04 | 신규/replay 모두 ACTIVE parent. terminal/진전 상태·raw-only는 원 Session 복구만 허용, full 삭제 차단 | 현재 authority/owner/tombstone·scope 관계·실제 경합. archive 기존 Create 오류 호환 유지, 삭제 부작용 없음 |
| CIS-G05 | 일관된 승인 snapshot을 반환하는 작은 provider·새 current/신규 실행 지원과 원 replay 분리 | 정확 manifest/typed 검증·legacy 누락·현재 cutover·Validate 후속 profile 차이 |
| CIS-G06 | 외부 I/O/ID는 Tx 밖·fence/Guard 뒤 비교·Insert+Complete 같은 Tx·UNKNOWN 원 key 복구 보장 | 실제 capability/carrier·SQL/index·암묵 FK/unique graph·모든 writer·운영 인계 |

위 채택 원칙은 재승인하지 않는다. G05/06의 물리 방법/증적과 CIS-A01~12는 남아 있다.
Application/Store·codec/조립과 명시한 격리 수용은 구현했다. 실제 승인 registry/provider·전체 writer/운영 수용은 별개다. Validate/Retry/Upload·인증/HTTP·ADR-076 전체를 확대 채택하지 않는다.

fingerprint A는 각 part의 UTF-8 byte 길이 ASCII decimal + NUL + 원 UTF-8 bytes를 누적한 SHA-256 hex다.
[Core helper](https://github.com/refinvest-dev/core-api/blob/f7fe434a8d65d0d826d9750da0272cb04f8189a5/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/support/TradingRequestChecks.kt)를 기준으로 대조한다.
key/owner/trace/clock/새 ID는 payload parts에 추가하지 않는다. owner·operation은 namespace다.
전체 VersionSet JSON을 기존 Create fingerprint에 새로 넣거나 normalization logical SHA를 재사용하지 않는다.

## 수용 계획과 현재 증거

아래 CIS-A는 이 문서의 로컬 계획 ID다. 정본 TR-ACC를 새로 정의하거나 실행 성공으로 표시하지 않는다.

| ID | 확인할 경계 |
|---|---|
| CIS-A01 | New의 RECEIVED/빈 slot·Run/Revision 부재·version/generation·UTC metadata, 잘못된 mode/zone/pin/ID·시각 거절 |
| CIS-A02 | canonical positive decimal int64·2^53 초과 보존·key ASCII/길이, reference scalar 100/101·supplementary·invalid UTF-8/단독 surrogate 거절·정상 U+FFFD 보존 |
| CIS-A03 | authority 매번 호출·Tx 밖·실패/취소 시 DB/ID/신규 pin 접수 없음. 실제 Member 권위는 별도 |
| CIS-A04 | foreign/absent·Account/Book tombstone·ACTIVE/ARCHIVED·잘못된 부모 관계와 MVP 조합. metadata read 허용과 혼동하지 않음 |
| CIS-A05 | 동일 key/payload 동시 생성은 Session 1개·mapping 1개. 다른 Book/입력은 conflict·추가 Session 없음 |
| CIS-A06 | 생략/null/명시 policy·reference absent/null/empty·원문 Unicode/NFC/NFD·JSON escape 등가의 byte oracle·원 pin으로 replay |
| CIS-A07 | resolver current 변경/장애·후발 승자 pin, legacy pin/mapping 누락·NULL resource·다른 owner/Book binding 손상 |
| CIS-A08 | RECEIVED→VALIDATING/terminal로 진전한 Session의 원 receipt replay. 현재 삭제/권한·raw-only와 full 삭제 구분 |
| CIS-A09 | Insert 후 Complete/부모 FK/commit 실패 전체 rollback, 부분 Result 미반환·부모 최신 pointer 비변경 |
| CIS-A10 | 삭제 차단/parent 상태 변경과 Create 경합, same key/different parent와 carrier/암묵 FK/unique 잠금 |
| CIS-A11 | missing/closed/foreign/nested Tx·callback 취소/panic cleanup, ID/pin provider I/O가 business Tx 밖임을 확인 |
| CIS-A12 | 응답 유실·commit UNKNOWN은 원 key/권위 fence로 복구. SELECT 0건만으로 재접수/미접수 확정 금지 |

[TR-ACC-IMPORT-001/004/007](https://github.com/refinvest-dev/context/blob/45473fb6f180cb2374e4b60ff1b2f9734edf8fab/docs/TRADING_REVIEW_ACCEPTANCE.md)과
[정본 상태 전이](https://github.com/refinvest-dev/context/blob/45473fb6f180cb2374e4b60ff1b2f9734edf8fab/docs/TRADING_REVIEW_ACCEPTANCE.md#31-tradingimportsession)의
생성/명시 Validate·timezone 부분만 연결한다. Create 격리 테스트로 dual-artifact/Compute/publication 전체 시나리오를 닫지 않는다.
착수 조사 당시에는 실행하지 않았으며 후속 [실제 Create 검증](../../engineering/IMPORT_CREATION_VERIFICATION.md)에서 CIS-A01~12의 수행 부분과 남은 조건을 구분한다. 전체 CIS/TR-ACC 종료나 HTTP/E2E 성공을 뜻하지 않는다.

## 후속 진행 순서

1. Create 한정 정책은 ADR-084로 확정됐다. 원 pin/replay·scalar 100·ACTIVE parent를 재승인하지 않고 실제 provider/legacy·Store 조건과 남은 다른 후보를 구분한다.
2. 승인된 pin profile/provider와 실제 Store 원자 경계·legacy 범위를 고정하고 명시적 격리 구현 전환을 정한다.
3. New/생성 Snapshot·Application/작은 Store·pin codec·조립·격리 PostgreSQL 검증까지 구현했다. 범용 Restore·실제 승인 registry/legacy 지원·전체 writer/UNKNOWN·HTTP 수용은 후속 범위다.
4. Get/List·Upload·Validate/Retry/Worker는 각각 후속 단위다. HTTP/권위/운영 인계는 별도 조건으로 유지한다.
